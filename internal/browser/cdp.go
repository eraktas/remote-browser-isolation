package browser

import (
	"context"
	"encoding/base64"
	"fmt"
	"log"
	"sync"
	"sync/atomic"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// ScreencastService, CDP üzerinden ekran görüntüsü akışı ve input yönetimi sağlar.
type ScreencastService struct {
	ctx         context.Context
	cancel      context.CancelFunc
	allocCancel context.CancelFunc // FIX: allocator context sızıntısını önle
	allocURL    string
	ImgChan     chan []byte
	StopChan    chan struct{}
	stopped     int32
	stopOnce    sync.Once        // FIX: çift close() panic'ini önle
	OnURLChange func(url string) // Callback for tracking active sections
}

// NewScreencastService yeni bir ScreencastService oluşturur.
func NewScreencastService() *ScreencastService {
	return NewScreencastServiceWithAllocatorURL("ws://127.0.0.1:9222/")
}

// NewScreencastServiceWithAllocatorURL, belirtilen CDP endpoint'i ile screencast servisi oluşturur.
func NewScreencastServiceWithAllocatorURL(allocURL string) *ScreencastService {
	if allocURL == "" {
		allocURL = "ws://127.0.0.1:9222/"
	}
	return &ScreencastService{
		allocURL: allocURL,
		ImgChan:  make(chan []byte, 30),
		StopChan: make(chan struct{}),
	}
}

// Start, Chrome'a bağlanır, sayfayı açar ve Screencast akışını başlatır.
func (s *ScreencastService) Start() error {
	// 1. Uzak Chrome'a bağlan
	// FIX: allocCancel discard edilmiyordu, struct'a kaydediliyor
	allocatorCtx, allocCancel := chromedp.NewRemoteAllocator(context.Background(), s.allocURL)
	s.allocCancel = allocCancel

	s.ctx, s.cancel = chromedp.NewContext(allocatorCtx)

	log.Println("CDP: Chrome'a bağlanılıyor...")

	// 2. Screencast event listener'ını kur (Önce kuruyoruz ki ilk sayfayı yakalasın)
	chromedp.ListenTarget(s.ctx, func(ev interface{}) {
		switch e := ev.(type) {
		case *page.EventScreencastFrame:
			// Base64 JPEG verisini decode et
			imgData, err := base64.StdEncoding.DecodeString(e.Data)
			if err != nil {
				log.Println("Frame decode hatası:", err)
				return
			}

			// Servis durduysa (Stop() çağrıldıysa) frame gönderme (panic önlenir)
			if atomic.LoadInt32(&s.stopped) == 1 {
				return
			}

			// Frame'i kanala gönder (bloklamadan)
			select {
			case s.ImgChan <- imgData:
			default:
				// Kanal doluysa eski frame'i atla (backpressure)
			}

			// ACK gönder — bunu göndermezsen bir sonraki frame gelmez!
			go func() {
				if err := chromedp.Run(s.ctx,
					page.ScreencastFrameAck(e.SessionID),
				); err != nil {
					log.Println("Frame ACK hatası:", err)
				}
			}()
		case *page.EventFrameNavigated:
			// Sadece ana frame'in değiştiğinden emin ol (reklam veya tracker iframe'leri atla)
			if e.Frame.ParentID == "" && s.OnURLChange != nil {
				s.OnURLChange(e.Frame.URL)
			}
		case *page.EventNavigatedWithinDocument:
			// Single-page application router değişimleri (PushState, Hash)
			if e.FrameID != "" && s.OnURLChange != nil {
				s.OnURLChange(e.URL)
			}
		}
	})

	// 3. Viewport ayarla ve sayfaya git
	if err := chromedp.Run(s.ctx,
		chromedp.EmulateViewport(1920, 1080),
		chromedp.Navigate("https://www.google.com"),
	); err != nil {
		return fmt.Errorf("CDP bağlantı/navigasyon hatası: %v", err)
	}

	log.Println("CDP: Google açıldı! Screencast başlatılıyor...")

	// 4. Screencast'i başlat (CDP'nin yerleşik stream özelliği)
	if err := chromedp.Run(s.ctx,
		page.StartScreencast().
			WithFormat(page.ScreencastFormatJpeg).
			WithQuality(60).
			WithMaxWidth(1920).
			WithMaxHeight(1080).
			WithEveryNthFrame(1),
	); err != nil {
		return fmt.Errorf("screencast başlatma hatası: %v", err)
	}

	log.Println("CDP: Screencast aktif!")
	return nil
}

// Stop, Screencast'i durdurur ve kaynakları temizler.
// FIX: sync.Once ile çift çağrılmaya karşı korunuyor.
func (s *ScreencastService) Stop() {
	if s.ctx != nil {
		_ = chromedp.Run(s.ctx, page.StopScreencast())
	}
	if s.cancel != nil {
		s.cancel()
	}
	// FIX: allocator context artık temizleniyor
	if s.allocCancel != nil {
		s.allocCancel()
	}

	atomic.StoreInt32(&s.stopped, 1)

	s.stopOnce.Do(func() {
		close(s.StopChan)

	})
}

// Navigate, Chrome'u belirtilen URL'ye yönlendirir.
func (s *ScreencastService) Navigate(url string) error {
	return chromedp.Run(s.ctx, chromedp.Navigate(url))
}

// --- Input Dispatch Metodları ---

// DispatchMouseEvent, kullanıcıdan gelen mouse eventini Chrome'a iletir.
func (s *ScreencastService) DispatchMouseEvent(eventType string, x, y float64, button string, buttons int64) error {
	var mouseType input.MouseType
	switch eventType {
	case "mousemove":
		mouseType = input.MouseMoved
	case "mousedown":
		mouseType = input.MousePressed
	case "mouseup":
		mouseType = input.MouseReleased
	default:
		mouseType = input.MouseMoved
	}

	var mouseButton input.MouseButton
	switch button {
	case "left":
		mouseButton = input.Left
	case "right":
		mouseButton = input.Right
	case "middle":
		mouseButton = input.Middle
	default:
		mouseButton = input.None
	}

	action := input.DispatchMouseEvent(mouseType, x, y).
		WithButton(mouseButton).
		WithButtons(buttons)

	// Tıklama ise clickCount ekle
	if mouseType == input.MousePressed {
		action = action.WithClickCount(1)
	}

	return chromedp.Run(s.ctx, action)
}

// specialKeys, ok tuşları ve fonksiyon tuşları gibi kb.Encode'un
// tanımadığı tuşları doğrudan CDP parametreleriyle eşler.
// FIX: Önceki implementasyon yanlış Unicode değerleri kullanıyordu
// (combining diacritic karakterler) ve kb.Encode bu değerleri tanımıyor,
// Chrome'a hiçbir şey gitmiyordu.
var specialKeys = map[string]struct {
	key  string
	code string
	vk   int64 // Windows Virtual Key Code
}{
	"ArrowDown":  {"ArrowDown", "ArrowDown", 40},
	"ArrowLeft":  {"ArrowLeft", "ArrowLeft", 37},
	"ArrowRight": {"ArrowRight", "ArrowRight", 39},
	"ArrowUp":    {"ArrowUp", "ArrowUp", 38},
	"Backspace":  {"Backspace", "Backspace", 8},
	"Tab":        {"Tab", "Tab", 9},
	"Enter":      {"Enter", "Enter", 13},
	"Escape":     {"Escape", "Escape", 27},
	"Delete":     {"Delete", "Delete", 46},
	"End":        {"End", "End", 35},
	"Home":       {"Home", "Home", 36},
	"PageDown":   {"PageDown", "PageDown", 34},
	"PageUp":     {"PageUp", "PageUp", 33},
	"Insert":     {"Insert", "Insert", 45},
	"CapsLock":   {"CapsLock", "CapsLock", 20},
	"NumLock":    {"NumLock", "NumLock", 144},
	"Alt":        {"Alt", "AltLeft", 18},
	"Control":    {"Control", "ControlLeft", 17},
	"Shift":      {"Shift", "ShiftLeft", 16},
	"Meta":       {"Meta", "MetaLeft", 91},
	"F1":         {"F1", "F1", 112},
	"F2":         {"F2", "F2", 113},
	"F3":         {"F3", "F3", 114},
	"F4":         {"F4", "F4", 115},
	"F5":         {"F5", "F5", 116},
	"F6":         {"F6", "F6", 117},
	"F7":         {"F7", "F7", 118},
	"F8":         {"F8", "F8", 119},
	"F9":         {"F9", "F9", 120},
	"F10":        {"F10", "F10", 121},
	"F11":        {"F11", "F11", 122},
	"F12":        {"F12", "F12", 123},
}

// DispatchKeyEvent, kullanıcıdan gelen klavye eventini Chrome'a iletir.
// FIX: Özel tuşlar (ok tuşları, F1-F12 vb.) artık doğrudan CDP
// input.DispatchKeyEvent ile gönderiliyor — önceki kb.Encode yaklaşımı
// yanlış Unicode değerleri nedeniyle bu tuşlar için hiçbir şey göndermiyordu.
func (s *ScreencastService) DispatchKeyEvent(eventType string, key string, code string) error {
	log.Printf("Key Event: type=%s key=%s code=%s", eventType, key, code)

	// Özel tuş mu kontrol et (ok tuşları, F1-F12, modifier tuşlar, vb.)
	if spec, ok := specialKeys[key]; ok {
		var evType input.KeyType
		switch eventType {
		case "keydown":
			evType = input.KeyDown
		case "keyup":
			evType = input.KeyUp
		default:
			return nil
		}
		return chromedp.Run(s.ctx,
			input.DispatchKeyEvent(evType).
				WithKey(spec.key).
				WithCode(spec.code).
				WithNativeVirtualKeyCode(spec.vk).
				WithWindowsVirtualKeyCode(spec.vk),
		)
	}

	// keyup — yazdırılabilir karakter için chromedp/kb yeterli
	// (kb.Encode keyDown+char+keyUp üçlüsünü üretiyor, keydown'da hepsini göndereceğiz)
	if eventType == "keyup" {
		return nil
	}

	// Yazdırılabilir tek karakter için kb.Encode
	runes := []rune(key)
	if len(runes) == 1 {
		events := kb.Encode(runes[0])
		for _, ev := range events {
			if err := chromedp.Run(s.ctx, ev); err != nil {
				log.Printf("Key dispatch hatası: %v", err)
				return err
			}
		}
		return nil
	}

	// Bilinmeyen tuş — sessizce atla
	log.Printf("Bilinmeyen tuş, atlanıyor: key=%s code=%s", key, code)
	return nil
}

// DispatchScrollEvent, kullanıcıdan gelen scroll eventini Chrome'a iletir.
func (s *ScreencastService) DispatchScrollEvent(x, y, deltaX, deltaY float64) error {
	return chromedp.Run(s.ctx,
		input.DispatchMouseEvent(input.MouseWheel, x, y).
			WithDeltaX(deltaX).
			WithDeltaY(deltaY),
	)
}

// InsertText, uzak tarayıcıdaki aktif alana metin ekler (paste akışı).
func (s *ScreencastService) InsertText(text string) error {
	return chromedp.Run(s.ctx, input.InsertText(text))
}

// GetSelectedText, uzak sayfadaki seçili metni döndürür (copy akışı).
func (s *ScreencastService) GetSelectedText() (string, error) {
	var selected string
	err := chromedp.Run(s.ctx, chromedp.Evaluate(`(() => {
		const el = document.activeElement;
		if (el && (el.tagName === "TEXTAREA" || el.tagName === "INPUT")) {
			const start = Number(el.selectionStart || 0);
			const end = Number(el.selectionEnd || 0);
			if (typeof el.value === "string" && end > start) {
				return el.value.slice(start, end);
			}
		}

		const sel = window.getSelection();
		return sel ? sel.toString() : "";
	})()`, &selected))
	if err != nil {
		return "", err
	}
	return selected, nil
}

// NavigateBack, tarayıcıyı geçmiş sayfaya gönderir.
func (s *ScreencastService) NavigateBack() error {
	return chromedp.Run(s.ctx, chromedp.Evaluate(`history.back()`, nil))
}

// NavigateForward, tarayıcıyı ileri sayfaya gönderir.
func (s *ScreencastService) NavigateForward() error {
	return chromedp.Run(s.ctx, chromedp.Evaluate(`history.forward()`, nil))
}

// Reload, mevcut sayfayı yeniler.
func (s *ScreencastService) Reload() error {
	return chromedp.Run(s.ctx, chromedp.Evaluate(`location.reload()`, nil))
}
