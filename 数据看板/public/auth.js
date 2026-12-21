(() => {
    const apiBase = window.location.pathname.startsWith('/kanban') ? '/kanban/api' : '/api';
    let user = null;
    let started = false;
    let platforms = [];
    const byId = id => document.getElementById(id);
    function setupLoginTheme() {
        const button = byId('login-theme-toggle');
        const sync = () => {
            const light = document.documentElement.dataset.theme === 'light';
            const action = light ? '切换深色模式' : '切换浅色模式';
            button.title = action;
            button.setAttribute('aria-label', action);
            button.querySelector('i').className = light ? 'fas fa-moon' : 'fas fa-sun';
        };
        button.addEventListener('click', () => {
            const theme = document.documentElement.dataset.theme === 'light' ? 'dark' : 'light';
            document.documentElement.dataset.theme = theme;
            try { localStorage.setItem('dashboard-theme', theme); } catch (_) { /* Theme still works without storage. */ }
            sync();
        });
        sync();
    }
    function setupAccountMenu() {
        const wrapper = byId('account-dropdown');
        const toggle = byId('account-toggle');
        const menu = byId('account-menu');
        const setOpen = open => {
            menu.hidden = !open;
            toggle.setAttribute('aria-expanded', String(open));
        };
        toggle.addEventListener('click', () => setOpen(menu.hidden));
        wrapper.addEventListener('pointerenter', event => { if (event.pointerType === 'mouse') setOpen(true); });
        wrapper.addEventListener('pointerleave', event => {
            if (event.pointerType === 'mouse' && !wrapper.contains(document.activeElement)) setOpen(false);
        });
        wrapper.addEventListener('focusout', event => { if (!wrapper.contains(event.relatedTarget)) setOpen(false); });
        wrapper.addEventListener('keydown', event => {
            if (event.key === 'Escape') { setOpen(false); toggle.focus(); }
        });
        document.addEventListener('click', event => { if (!wrapper.contains(event.target)) setOpen(false); });
        menu.addEventListener('click', event => { if (event.target.closest('button')) setOpen(false); });
    }
    function setupPasswordVisibility() {
        document.querySelectorAll('input[type="password"]').forEach((input, index) => {
            if (!input.id) input.id = `password-field-${index}`;
            const wrapper = document.createElement('span');
            wrapper.className = 'password-field';
            input.parentNode.insertBefore(wrapper, input);
            wrapper.append(input);
            const button = document.createElement('button');
            button.type = 'button'; button.className = 'password-visibility';
            button.setAttribute('aria-controls', input.id);
            const sync = visible => {
                input.type = visible ? 'text' : 'password';
                button.title = visible ? '隐藏密码' : '显示密码';
                button.setAttribute('aria-label', button.title);
                button.setAttribute('aria-pressed', String(visible));
                button.innerHTML = `<i class="fas ${visible ? 'fa-eye-slash' : 'fa-eye'}" aria-hidden="true"></i>`;
            };
            sync(false);
            button.addEventListener('click', event => {
                event.preventDefault();
                sync(input.type === 'password');
                input.focus();
            });
            input.form?.addEventListener('reset', () => sync(false));
            wrapper.append(button);
        });
    }
    async function api(path, method = 'GET', body) {
        const response = await fetch(`${apiBase}${path}`, {
            method, credentials: 'same-origin',
            headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'Dashboard' },
            body: body === undefined ? undefined : JSON.stringify(body)
        });
        const result = await response.json();
        if (!response.ok || result.code !== 200) {
            if (response.status === 401 && path !== '/auth/login' && path !== '/auth/me') location.reload();
            throw new Error(result.msg || '请求失败');
        }
        return result.data;
    }
    function platformChecks(container, selected) {
        container.replaceChildren();
        platforms.forEach(platform => {
            const label = document.createElement('label');
            const input = document.createElement('input');
            input.type = 'checkbox'; input.value = platform.code; input.checked = selected.includes(platform.code);
            label.append(input, document.createTextNode(platform.name)); container.append(label);
        });
    }
    function selectedCodes(container) { return [...container.querySelectorAll('input:checked')].map(input => input.value); }
    async function loadUsers() {
        const users = await api('/admin/users');
        const body = byId('users-body'); body.replaceChildren();
        users.forEach(account => {
            const row = document.createElement('tr');
            [account.username, account.role === 'admin' ? '管理员' : '普通用户', account.enabled ? '启用' : '停用'].forEach(value => {
                const cell = document.createElement('td'); cell.textContent = value; row.append(cell);
            });
            const grants = document.createElement('td');
            if (account.role === 'admin') grants.textContent = '全部平台';
            else { grants.className = 'platform-checks'; platformChecks(grants, account.platforms || []); }
            row.append(grants);
            const actions = document.createElement('td'); actions.className = 'account-actions';
            const action = (text, callback) => {
                const button = document.createElement('button'); button.type = 'button'; button.textContent = text; button.className = 'text-blue-400';
                button.addEventListener('click', async () => {
                    button.disabled = true;
                    try { await callback(); } catch (error) { byId('accounts-message').textContent = error.message; } finally { button.disabled = false; }
                }); actions.append(button);
            };
            if (account.role !== 'admin') {
                action('保存授权', async () => { await api(`/admin/users/${account.id}`, 'PUT', { enabled: account.enabled, platforms: selectedCodes(grants) }); await loadUsers(); byId('accounts-message').textContent = '平台授权已保存，旧会话已失效'; });
                action(account.enabled ? '停用' : '启用', async () => {
                    if (!confirm(`确认${account.enabled ? '停用' : '启用'}账号 ${account.username}？`)) return;
                    await api(`/admin/users/${account.id}`, 'PUT', { enabled: !account.enabled, platforms: selectedCodes(grants) }); await loadUsers();
                });
                action('重置密码', async () => {
                    const password = prompt(`为 ${account.username} 设置新临时密码（6-72字节，下次登录必须修改）：`);
                    if (password === null) return;
                    await api(`/admin/users/${account.id}/password`, 'POST', { password }); byId('accounts-message').textContent = '密码已重置，旧会话已失效';
                });
                action('删除', async () => {
                    if (!confirm(`确认删除账号 ${account.username}？不会删除业务数据，账号名不可重复使用。`)) return;
                    await api(`/admin/users/${account.id}`, 'DELETE'); await loadUsers();
                });
            } else actions.textContent = '初始管理员受保护';
            row.append(actions); body.append(row);
        });
    }
    function openPassword() {
        byId('password-form').reset(); byId('password-message').textContent = '';
        byId('cancel-password').hidden = user.must_change_password;
        byId('password-notice').textContent = user.must_change_password ? '首次登录或密码已重置，请先修改密码。' : '修改后所有旧会话失效，需要重新登录。';
        byId('password-dialog').showModal();
    }
    async function activate(account) {
        user = account; window.dashboardUser = account;
        byId('login-screen').hidden = true;
        byId('signed-in-name').textContent = `${account.username} · ${account.role === 'admin' ? '管理员' : '普通用户'}`;
        const admin = account.role === 'admin';
        document.querySelector('#module-select option[value="external"]').hidden = !admin;
        document.querySelector('#module-select option[value="external"]').disabled = !admin;
        document.getElementById('external-filter-menu').hidden = !admin;
        document.querySelector('#module-select option[value="accounts"]').hidden = !admin;
        document.querySelector('#module-select option[value="accounts"]').disabled = !admin;
        if (account.must_change_password) { openPassword(); return; }
        byId('authenticated-app').hidden = false;
        if (!started) { started = true; document.dispatchEvent(new Event('dashboard-authenticated')); }
        if (admin) {
            try { platforms = await api('/admin/platforms'); platformChecks(byId('create-platforms'), []); await loadUsers(); }
            catch (error) { byId('accounts-message').textContent = error.message; }
        }
    }
    async function logout() {
        try { await api('/auth/logout', 'POST'); location.reload(); }
        catch (error) { alert(error.message); }
    }
    document.addEventListener('DOMContentLoaded', async () => {
        setupLoginTheme();
        setupAccountMenu();
        setupPasswordVisibility();
        byId('login-form').addEventListener('submit', async event => {
            event.preventDefault(); const form = event.currentTarget; const button = form.querySelector('[type="submit"]'); button.disabled = true;
            try { await activate(await api('/auth/login', 'POST', Object.fromEntries(new FormData(form)))); form.reset(); }
            catch (error) { byId('login-message').textContent = error.message; } finally { button.disabled = false; }
        });
        byId('logout-button').addEventListener('click', logout);
        byId('password-logout').addEventListener('click', logout);
        byId('open-password').addEventListener('click', openPassword);
        byId('cancel-password').addEventListener('click', () => byId('password-dialog').close());
        byId('password-dialog').addEventListener('cancel', event => { if (user?.must_change_password) event.preventDefault(); });
        byId('password-form').addEventListener('submit', async event => {
            event.preventDefault(); const data = Object.fromEntries(new FormData(event.currentTarget));
            if (data.new_password !== data.confirm_password) { byId('password-message').textContent = '两次新密码不一致'; return; }
            const button = event.currentTarget.querySelector('[type="submit"]'); button.disabled = true;
            try { await api('/auth/password', 'POST', data); location.reload(); }
            catch (error) { byId('password-message').textContent = error.message; } finally { button.disabled = false; }
        });
        byId('user-create-form').addEventListener('submit', async event => {
            event.preventDefault(); const form = event.currentTarget; const button = form.querySelector('[type="submit"]'); button.disabled = true;
            try {
                await api('/admin/users', 'POST', { ...Object.fromEntries(new FormData(form)), platforms: selectedCodes(byId('create-platforms')) });
                form.reset(); byId('accounts-message').textContent = '账号已创建，请通过安全渠道告知初始密码'; await loadUsers();
            } catch (error) { byId('accounts-message').textContent = error.message; } finally { button.disabled = false; }
        });
        try { await activate(await api('/auth/me')); }
        catch (error) { byId('login-message').textContent = error.message; }
    });
})();