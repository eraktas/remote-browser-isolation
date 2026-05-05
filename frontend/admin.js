document.addEventListener('DOMContentLoaded', () => {
    const sessionBody = document.getElementById('sessionBody');
    const requestsBody = document.getElementById('requestsBody');
    const totalCountEl = document.getElementById('totalCount');
    const activeCountEl = document.getElementById('activeCount');
    const requestsCountEl = document.getElementById('requestsCount');
    const refreshBtn = document.getElementById('refreshBtn');
    const logoutBtn = document.getElementById('logoutBtn');

    // Modal elements
    const confirmModal = document.getElementById('confirmModal');
    const confirmSessionId = document.getElementById('confirmSessionId');
    const confirmNotifyCheck = document.getElementById('confirmNotifyCheck');
    const kickReasonInput = document.getElementById('kickReasonInput');
    const confirmCancelBtn = document.getElementById('confirmCancelBtn');
    const confirmActionBtn = document.getElementById('confirmActionBtn');

    let fetchInterval = null;

    // Custom confirm modal logic
    const showConfirmModal = (sessionId) => {
        return new Promise((resolve) => {
            confirmSessionId.textContent = sessionId;
            confirmNotifyCheck.checked = true; // Default to notify
            confirmModal.classList.add('show');
            
            const cleanup = () => {
                confirmCancelBtn.removeEventListener('click', onCancel);
                confirmActionBtn.removeEventListener('click', onConfirm);
                confirmModal.classList.remove('show');
            };

            const onCancel = () => {
                cleanup();
                resolve(null);
            };

            const onConfirm = () => {
                cleanup();
                resolve({ notify: confirmNotifyCheck.checked, reason: kickReasonInput ? kickReasonInput.value.trim() : "" });
            };

            confirmCancelBtn.addEventListener('click', onCancel);
            if (kickReasonInput) kickReasonInput.value = '';
            confirmActionBtn.addEventListener('click', onConfirm);
        });
    };

    // Fetch and render data
    const fetchSessions = async () => {
        try {
            refreshBtn.classList.add('spinning');
            const response = await fetch('/api/admin/sessions');
            
            if (response.status === 401) {
                // Unauthorized, session expired or not logged in
                window.location.href = '/login.html';
                return;
            }
            
            if (!response.ok) throw new Error('Network response was not ok');
            
            const sessions = await response.json();
            renderSessions(sessions);
            await fetchRequests();
        } catch (error) {
            console.error('Error fetching sessions:', error);
            if (sessionBody.innerHTML.includes('Loading')) {
                sessionBody.innerHTML = `<tr class="empty-row"><td colspan="6">Failed to load session data. Please ensure the server is running.</td></tr>`;
            }
        } finally {
            setTimeout(() => refreshBtn.classList.remove('spinning'), 500); // Minimum spin duration for visual feedback
        }
    };

    // Render table rows
    const renderSessions = (sessions) => {
        if (!sessions || sessions.length === 0) {
            sessionBody.innerHTML = `<tr class="empty-row"><td colspan="8">No sessions found. Waiting for connections...</td></tr>`;
            totalCountEl.innerText = '0';
            activeCountEl.innerText = '0';
            return;
        }

        let activeCount = 0;
        
        const html = sessions.map(session => {
            if (session.status === 'Active') activeCount++;

            const statusClass = session.status.toLowerCase();
            
            const startMoment = moment(session.start_time);
            const endMoment = session.end_time ? moment(session.end_time) : null;
            
            const startDisplay = startMoment.format('MMM DD, HH:mm:ss');
            const endDisplay = endMoment ? endMoment.format('HH:mm:ss') : '-';
            
            // Calculate duration
            const referenceTime = endMoment || moment();
            const durationArr = moment.duration(referenceTime.diff(startMoment));
            let durationStr = '';
            if (durationArr.hours() > 0) durationStr += `${Math.floor(durationArr.asHours())}h `;
            if (durationArr.minutes() > 0 || durationArr.hours() > 0) durationStr += `${durationArr.minutes()}m `;
            durationStr += `${durationArr.seconds()}s`;

            // Kick Action Button
            let actionHtml = '';
            if (session.status === 'Active') {
                actionHtml = `<button class="kick-btn" data-session="${session.id}" title="Kick User">
                    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="7.86 2 16.14 2 22 7.86 22 16.14 16.14 22 7.86 22 2 16.14 2 7.86 7.86 2"></polygon><line x1="15" y1="9" x2="9" y2="15"></line><line x1="9" y1="9" x2="15" y2="15"></line></svg>
                    Kick
                </button>`;
            } else {
                actionHtml = `<span style="color:var(--text-muted); font-size:13px;">-</span>`;
            }

            return `
                <tr>
                    <td>
                        <span class="badge ${statusClass}">${session.status}</span>
                    </td>
                    <td><span style="font-weight: 500">${session.username || 'Unknown'}</span></td>
                    <td><span class="mono">${session.id}</span></td>
                    <td>${startDisplay}</td>
                    <td>${endDisplay}</td>
                    <td><span class="url-text" title="${session.active_url}">${session.active_url || '-'}</span></td>
                    <td>${durationStr}</td>
                    <td>${actionHtml}</td>
                </tr>
            `;
        }).join('');

        sessionBody.innerHTML = html;
        totalCountEl.innerText = sessions.length;
        activeCountEl.innerText = activeCount;
        
        // Attach Event Listeners to Kick buttons
        document.querySelectorAll('.kick-btn').forEach(btn => {
            btn.addEventListener('click', async (e) => {
                const sId = e.currentTarget.getAttribute('data-session');
                const result = await showConfirmModal(sId);
                if (result !== null) {
                    await kickSession(sId, result.notify, result.reason);
                }
            });
        });
    };

    // Kick Session Call
    const kickSession = async (sessionId, notify, reason) => {
        try {
            const res = await fetch('/api/admin/sessions/kick', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ session_id: sessionId, notify: notify, reason: reason })
            });
            
            if (res.status === 401) {
                window.location.href = '/login.html';
                return;
            }

            if (!res.ok) {
                const err = await res.json();
                alert(`Error kicking session: ${err.error}`);
            } else {
                // Immediately refresh table to show it as offline
                fetchSessions();
            }
        } catch (error) {
            console.error('Kick request failed', error);
        }
    };

    // Fetch and render requests
    const fetchRequests = async () => {
        try {
            const response = await fetch('/api/admin/requests');
            if (response.status === 401) return;
            const requests = await response.json();
            renderRequests(requests);
        } catch (error) {
            console.error('Error fetching requests:', error);
        }
    };

    const renderRequests = (requests) => {
        requestsCountEl.innerText = requests ? requests.length : 0;
        
        if (!requests || requests.length === 0) {
            requestsBody.innerHTML = `<tr class="empty-row"><td colspan="3">No pending access requests.</td></tr>`;
            return;
        }

        const html = requests.map(req => {
            const timeDisplay = moment(req.created_at).fromNow();
            return `
                <tr>
                    <td><strong>${req.username}</strong></td>
                    <td>${timeDisplay}</td>
                    <td>
                        <div style="display:flex; gap:8px;">
                            <button class="btn-success req-btn" data-id="${req.id}" data-action="approve" style="padding:4px 8px; border:none; border-radius:6px; cursor:pointer; background:#10b981; color:white; font-size:12px;">Approve</button>
                            <button class="btn-danger req-btn" data-id="${req.id}" data-action="reject" style="padding:4px 8px; border:none; border-radius:6px; cursor:pointer; font-size:12px;">Reject</button>
                        </div>
                    </td>
                </tr>
            `;
        }).join('');

        requestsBody.innerHTML = html;

        document.querySelectorAll('.req-btn').forEach(btn => {
            btn.addEventListener('click', async (e) => {
                const reqId = e.currentTarget.getAttribute('data-id');
                const action = e.currentTarget.getAttribute('data-action');
                await handleRequestAction(reqId, action);
            });
        });
    };

    const handleRequestAction = async (requestId, action) => {
        try {
            const endpoint = `/api/admin/requests/${action}`;
            const res = await fetch(endpoint, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ request_id: requestId })
            });

            if (res.ok) {
                fetchSessions(); // Refresh UI
            }
        } catch (error) {
            console.error(`Failed to ${action} request`, error);
        }
    };

    // Event Listeners
    refreshBtn.addEventListener('click', fetchSessions);
    
    // Logout Handler
    if (logoutBtn) {
        logoutBtn.addEventListener('click', async () => {
            try {
                await fetch('/api/auth/logout', { method: 'POST' });
            } finally {
                window.location.href = '/login.html';
            }
        });
    }

    // Initial fetch & Auto-refresh (every 2 seconds for real-time feel)
    fetchSessions();
    fetchInterval = setInterval(fetchSessions, 2000);
});
