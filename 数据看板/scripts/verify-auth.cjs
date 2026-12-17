const fs = require('fs');
const assert = require('node:assert/strict');
const crypto = require('crypto');
const initial = fs.readFileSync('/workspace/.env', 'utf8').match(/^ADMIN_INITIAL_PASSWORD=(.+)$/m)[1].trim();
const base = 'http://host.docker.internal:8081/api';
async function request(path, method = 'GET', body, cookie = '', expected = 200) {
    const response = await fetch(base + path, {
        method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'Dashboard', ...(cookie ? { Cookie: cookie } : {}) },
        body: body === undefined ? undefined : JSON.stringify(body)
    });
    const result = await response.json();
    assert.equal(response.status, expected, path + ': ' + JSON.stringify(result));
    return { data: result.data, cookie: response.headers.get('set-cookie')?.split(';')[0] };
}
(async () => {
    await request('/summary', 'GET', undefined, '', 401);
    let admin = (await request('/auth/login', 'POST', { username: 'admin', password: initial })).cookie;
    const me = await request('/auth/me', 'GET', undefined, admin);
    const temporary = crypto.randomBytes(24).toString('hex');
    if (me.data.must_change_password) await request('/summary', 'GET', undefined, admin, 403);
    await request('/auth/password', 'POST', { old_password: initial, new_password: temporary }, admin);
    await request('/auth/me', 'GET', undefined, admin, 401);
    admin = (await request('/auth/login', 'POST', { username: 'admin', password: temporary })).cookie;
    let id;
    try {
        const username = 'verify_' + Date.now();
        const password = crypto.randomBytes(20).toString('hex');
        const changed = crypto.randomBytes(20).toString('hex');
        id = (await request('/admin/users', 'POST', { username, password, platforms: ['028'] }, admin)).data.id;
        let cookie = (await request('/auth/login', 'POST', { username, password })).cookie;
        await request('/auth/password', 'POST', { old_password: password, new_password: changed }, cookie);
        cookie = (await request('/auth/login', 'POST', { username, password: changed })).cookie;
        await request('/admin/users', 'GET', undefined, cookie, 403);
        const dates = 'start_date=2026-12-12&end_date=2026-12-15';
        const rows = (await request('/dramas?' + dates, 'GET', undefined, cookie)).data;
        assert.equal(rows.length, 2724); assert.ok(rows.every(row => row.platform === '028'));
        assert.equal((await request('/summary?' + dates, 'GET', undefined, admin)).data.play_count, 1279030);
        assert.equal((await request('/summary?' + dates, 'GET', undefined, cookie)).data.play_count, 591091);
        assert.equal((await request('/summary?platform=101&record_id=19297', 'GET', undefined, cookie)).data.play_count, 0);
        await request('/trend?' + dates, 'GET', undefined, admin);
        const trend = (await request('/trend?' + dates, 'GET', undefined, cookie)).data;
        assert.equal(trend.reduce((sum, row) => sum + row.play_count, 0), 591091);
        await request('/admin/users/' + id, 'PUT', { enabled: false, platforms: ['028'] }, admin);
        await request('/auth/me', 'GET', undefined, cookie, 401);
        await request('/admin/users/' + id, 'PUT', { enabled: true, platforms: ['119'] }, admin);
        cookie = (await request('/auth/login', 'POST', { username, password: changed })).cookie;
        await request('/admin/users/' + id + '/password', 'POST', { password }, admin);
        await request('/auth/me', 'GET', undefined, cookie, 401);
        await request('/admin/users/' + id, 'DELETE', undefined, admin); id = undefined;
        await request('/admin/users/1', 'DELETE', undefined, admin, 400);
        console.log('PASS: login, forced password change, logout/revocation, account CRUD, platform isolation, cache isolation, disabled/reset sessions, protected admin');
    } finally {
        if (id) await request('/admin/users/' + id, 'DELETE', undefined, admin);
        await request('/auth/password', 'POST', { old_password: temporary, new_password: initial }, admin);
    }
})().catch(error => { console.error(error); process.exitCode = 1; });