package browser

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

type Manager struct {
	cmd         *exec.Cmd
	cancel      context.CancelFunc
	userDataDir string
	debugPort   int
	display     string
	audioSink   string
}

func New() *Manager {
	return NewWithDebugPort(9222, "", "")
}

func NewWithDebugPort(debugPort int, display string, audioSink string) *Manager {
	if debugPort <= 0 {
		debugPort = 9222
	}
	return &Manager{
		debugPort: debugPort,
		display:   display,
		audioSink: audioSink,
	}
}

// Start, Chromium/Chrome tarayıcıyı başlatır (Mac/Win/Linux uyumlu)
func (m *Manager) Start() error {
	// 1) Chrome/Chromium binary yolunu bul
	chromePath := getChromePath()
	if chromePath == "" {
		return fmt.Errorf("chrome executable not found (mac: install Google Chrome or ensure /Applications/Google Chrome.app exists)")
	}

	// 2) Her çalıştırmada unique profile dir (lock sorunlarını azaltır)
	userDataDir, err := os.MkdirTemp("", "remote-browser-profile-*")
	if err != nil {
		return fmt.Errorf("failed to create user data dir: %v", err)
	}
	m.userDataDir = userDataDir

	// 3) Context oluştur (Stop() => process kill)
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel

	// 4) Chrome argümanları
	args := []string{
		fmt.Sprintf("--remote-debugging-port=%d", m.debugPort),
		"--no-first-run",
		"--no-default-browser-check",
		fmt.Sprintf("--user-data-dir=%s", userDataDir),
		"--window-size=1920,1080",
		"--window-position=0,0",
		"--kiosk",
		"--force-device-scale-factor=1",
		"--high-dpi-support=1",
		"--disable-infobars",
		"--disable-notifications",
		"--remote-allow-origins=*",
		"about:blank",
	}
	if runtime.GOOS == "linux" {
		// Container/root altında Chromium'ın güvenilir açılması için.
		args = append(args, "--no-sandbox", "--disable-dev-shm-usage")
	}

	// 5) Komutu oluştur (macOS open fallback desteği)
	if runtime.GOOS == "darwin" && filepath.Base(chromePath) == "open" {
		// open -a "Google Chrome" --args <flags...>
		openArgs := []string{"-a", "Google Chrome", "--args"}
		openArgs = append(openArgs, args...)
		m.cmd = exec.CommandContext(ctx, chromePath, openArgs...)
	} else {
		m.cmd = exec.CommandContext(ctx, chromePath, args...)
	}

	// 5.5) Set per-user environment to isolate X11 and Audio
	env := os.Environ()
	if m.display != "" {
		env = append(env, fmt.Sprintf("DISPLAY=%s", m.display))
	}
	if m.audioSink != "" {
		// Chrome respects PULSE_SINK to direct output to a specific device
		env = append(env, fmt.Sprintf("PULSE_SINK=%s", m.audioSink))
	}
	m.cmd.Env = env

	log.Printf("Chrome başlatılıyor: %s (DISPLAY=%s, PULSE_SINK=%s)\n", chromePath, m.display, m.audioSink)

	// 6) Asenkron başlat
	if err := m.cmd.Start(); err != nil {
		_ = os.RemoveAll(userDataDir)
		return fmt.Errorf("failed to start chrome: %v", err)
	}

	go func() {
		err := m.cmd.Wait()
		if err != nil {
			log.Printf("Chrome process exited with error: %v\n", err)
		} else {
			log.Println("Chrome process exited gracefully")
		}
	}()

	// 7) FIX: Sabit time.Sleep yerine CDP debug port'unu polling ile bekle.
	// Bu, Chrome açılmadan önce CDP bağlantısı denenmesini önler.
	if err := m.waitForCDPReady(); err != nil {
		_ = os.RemoveAll(userDataDir)
		return fmt.Errorf("chrome did not become ready: %v", err)
	}

	return nil
}

// waitForCDPReady, Chrome'un CDP debug endpoint'ini hazır olana kadar polling yapar.
// FIX: Önceki implementasyonda sabit time.Sleep(1s) kullanılıyordu.
// Yavaş sistemlerde veya Docker'da bu süre yeterli olmayabilir → CDP connect hatası.
// Şimdi /json/version endpoint'ine HTTP GET atılıyor, max 10 saniye bekleniyor.
func (m *Manager) waitForCDPReady() error {
	client := &http.Client{Timeout: 500 * time.Millisecond}
	versionURL := fmt.Sprintf("http://127.0.0.1:%d/json/version", m.debugPort)
	for i := 0; i < 40; i++ {
		resp, err := client.Get(versionURL)
		if err == nil {
			_ = resp.Body.Close()
			log.Printf("Chrome CDP hazır! (port=%d)", m.debugPort)
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("timeout: CDP port %d did not respond after 10s", m.debugPort)
}

// Stop, çalışan tarayıcıyı kapatır
func (m *Manager) Stop() {
	if m.cancel != nil {
		m.cancel()
	}
	// Temp profili temizle
	if m.userDataDir != "" {
		_ = os.RemoveAll(m.userDataDir)
		m.userDataDir = ""
	}
}

// getChromePath, işletim sistemine göre Chrome binary yolunu döndürür.
// macOS'te önce .app içindeki binary'yi dener, yoksa 'open' fallback döndürür.
func getChromePath() string {
	switch runtime.GOOS {
	case "windows":
		paths := []string{
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		}
		for _, p := range paths {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}

	case "linux":
		paths := []string{
			"/usr/bin/google-chrome",
			"/usr/bin/google-chrome-stable",
			"/usr/bin/chromium",
			"/usr/bin/chromium-browser",
		}
		for _, p := range paths {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}

	case "darwin":
		home, _ := os.UserHomeDir()
		appRoots := []string{
			"/Applications",
			filepath.Join(home, "Applications"),
		}

		// Yaygın tarayıcılar (Chrome öncelikli)
		apps := []string{
			"Google Chrome.app/Contents/MacOS/Google Chrome",
			"Chromium.app/Contents/MacOS/Chromium",
			"Brave Browser.app/Contents/MacOS/Brave Browser",
			"Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}

		for _, root := range appRoots {
			for _, rel := range apps {
				p := filepath.Join(root, rel)
				if _, err := os.Stat(p); err == nil {
					return p
				}
			}
		}

		// Fallback: /usr/bin/open
		if p, err := exec.LookPath("open"); err == nil {
			return p
		}
	}

	// Son çare: PATH üzerinden dene
	candidates := []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome"}
	for _, name := range candidates {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}

	return ""
}
