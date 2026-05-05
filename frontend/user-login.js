document.addEventListener('DOMContentLoaded', () => {
    const loginForm = document.getElementById('loginForm');
    const usernameInput = document.getElementById('username');
    const passwordInput = document.getElementById('password');
    const loginBtn = document.getElementById('loginBtn');
    const registerBtn = document.getElementById('registerBtn');
    const errorMsg = document.getElementById('errorMessage');
    const infoMsg = document.getElementById('infoMessage');

    const showError = (msg) => {
        infoMsg.style.display = 'none';
        errorMsg.textContent = msg;
        errorMsg.style.display = 'block';
    };

    const showInfo = (msg) => {
        errorMsg.style.display = 'none';
        infoMsg.textContent = msg;
        infoMsg.style.display = 'block';
    };

    const clearMessages = () => {
        errorMsg.style.display = 'none';
        infoMsg.style.display = 'none';
    };

    const disableForm = (disabled) => {
        usernameInput.disabled = disabled;
        passwordInput.disabled = disabled;
        loginBtn.disabled = disabled;
        registerBtn.disabled = disabled;
        loginBtn.style.opacity = disabled ? '0.5' : '1';
        registerBtn.style.opacity = disabled ? '0.5' : '1';
    };

    const handleAuth = async (action) => {
        const username = usernameInput.value.trim();
        const password = passwordInput.value;

        if (!username || !password) {
            showError("Please enter both username and password.");
            return;
        }

        clearMessages();
        disableForm(true);

        const endpoint = action === 'login' ? '/api/auth/user/login' : '/api/auth/user/register';
        const originalBtnText = action === 'login' ? loginBtn.textContent : registerBtn.textContent;
        const targetBtn = action === 'login' ? loginBtn : registerBtn;

        targetBtn.textContent = 'Processing...';

        try {
            const response = await fetch(endpoint, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ username, password })
            });

            const data = await response.json();

            if (response.ok) {
                if (action === 'register') {
                    showInfo("Account created successfully! Please Sign In.");
                    usernameInput.value = '';
                    passwordInput.value = '';
                } else {
                    // Login successful, redirect to root which will serve index.html
                    window.location.href = '/';
                }
            } else {
                // Handle different HTTP status codes explicitly
                if (response.status === 403) {
                    showInfo(data.error || "Your account is suspended. An access request was sent to the admin.");
                } else {
                    showError(data.error || `Authentication failed (${response.status})`);
                }
            }
        } catch (error) {
            showError("Network error. Please make sure the server is running.");
            console.error('Auth error:', error);
        } finally {
            disableForm(false);
            targetBtn.textContent = originalBtnText;
        }
    };

    loginBtn.addEventListener('click', () => handleAuth('login'));
    registerBtn.addEventListener('click', () => handleAuth('register'));

    // Allow pressing Enter to submit
    passwordInput.addEventListener('keypress', (e) => {
        if (e.key === 'Enter') {
            e.preventDefault();
            handleAuth('login');
        }
    });
});
