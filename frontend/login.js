document.addEventListener('DOMContentLoaded', () => {
    const loginForm = document.getElementById('loginForm');
    const usernameInput = document.getElementById('username');
    const passwordInput = document.getElementById('password');
    const errorMsg = document.getElementById('errorMessage');
    const submitBtn = document.getElementById('submitBtn');

    // Remove error when typing
    const hideError = () => {
        errorMsg.classList.remove('show');
        errorMsg.textContent = '';
    };

    usernameInput.addEventListener('input', hideError);
    passwordInput.addEventListener('input', hideError);

    loginForm.addEventListener('submit', async (e) => {
        e.preventDefault();

        const username = usernameInput.value.trim();
        const password = passwordInput.value;

        if (!username || !password) return;

        // Set Loading State
        submitBtn.classList.add('loading');
        hideError();

        try {
            const response = await fetch('/api/auth/login', {
                method: 'POST',
                headers: {
                    'Content-Type': 'application/json'
                },
                body: JSON.stringify({ username, password })
            });

            if (response.ok) {
                // Success! Redirect to the protected admin dashboard
                window.location.href = '/admin.html';
                return; // don't remove loading spinner since page is navigating
            }

            // Handle errors
            if (response.status === 401) {
                throw new Error('Invalid username or password');
            } else {
                const data = await response.json();
                throw new Error(data.error || 'Failed to authenticate');
            }

        } catch (err) {
            errorMsg.textContent = err.message;
            errorMsg.classList.add('show');
            submitBtn.classList.remove('loading');
            
            // Add a small shake animation to form
            loginForm.animate([
                { transform: 'translateX(0)' },
                { transform: 'translateX(-5px)' },
                { transform: 'translateX(5px)' },
                { transform: 'translateX(-5px)' },
                { transform: 'translateX(0)' }
            ], { duration: 300, easing: 'ease-in-out' });
        }
    });
});
