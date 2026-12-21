/* External crawl snapshots. All imported strings are rendered as text, never HTML. */
(() => {
    const apiBase = window.location.pathname.startsWith('/kanban') ? '/kanban/api' : '/api';
    const byId = id => document.getElementById(id);
    let loaded = false, page = 1, total = 0, commentPage = 1, commentTotal = 0, sort = 'comments_24h', direction = 'desc';
    let selected = null, revision = 0, commentRevision = 0;
    const charts = {};
    let chartHighlightTimer = 0;
    const number = value => Number(value || 0).toLocaleString('zh-CN');
    const date = value => value ? new Date(value).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false }) : '—';
    async function api(path, params) {
        const response = await fetch(`${apiBase}/external/${path}?${new URLSearchParams(params || {})}`, { credentials: 'same-origin' });
        if (response.status === 401) { location.reload(); throw new Error('登录已过期'); }
        const result = await response.json();
        if (!response.ok || result.code !== 200) throw new Error(result.msg || '外部数据请求失败');
        return result.data;
    }
    function pagination(prefix, current, count) {
        byId(`${prefix}-page`).textContent = `第 ${current} / ${Math.max(1, Math.ceil(count / 20))} 页 · 共 ${number(count)} 条`;
        byId(`${prefix}-prev`).disabled = current <= 1;
        byId(`${prefix}-next`).disabled = current * 20 >= count;
    }
    function row(body, values, action) {
        const tr = document.createElement('tr');
        values.forEach((value, index) => {
            const td = document.createElement('td');
            if (action && index === 1) {
                const button = document.createElement('button');
                button.type = 'button';
                button.className = 'external-drama-link';
                button.textContent = value;
                button.title = '点击查看评论明细';
                button.setAttribute('aria-label', `查看${value}的评论明细`);
                button.addEventListener('click', action);
                td.append(button);
            } else td.textContent = value;
            tr.append(td);
        });
        body.append(tr);
    }
    function resetDetail() {
        selected = null; commentRevision++;
        byId('external-detail').hidden = true;
        byId('external-comments').replaceChildren();
        byId('external-daily').replaceChildren();
    }
    function chartColors() {
        return document.documentElement.dataset.theme === 'light'
            ? { text: '#334155', grid: '#cbd5e1', bar: '#2563eb', label: '#1d4ed8' }
            : { text: '#e2e8f0', grid: '#475569', bar: '#60a5fa', label: '#bfdbfe' };
    }
    function renderTopChart(elementId, items, metric) {
        if (!window.echarts) return;
        const element = byId(elementId);
        const chart = charts[elementId] || (charts[elementId] = echarts.init(element));
        const colors = chartColors();
        const rows = [...items].reverse();
        chart.setOption({
            animationDuration: 700,
            animationDurationUpdate: 650,
            animationEasing: 'cubicOut',
            animationEasingUpdate: 'cubicInOut',
            grid: { left: 12, right: 58, top: 8, bottom: 24, containLabel: true },
            xAxis: { type: 'value', minInterval: 1, axisLabel: { color: colors.text }, splitLine: { lineStyle: { color: colors.grid, type: 'dashed' } } },
            yAxis: {
                type: 'category',
                data: rows.map(item => item.name || item.video_id),
                axisLabel: {
                    color: colors.text,
                    width: 170,
                    overflow: 'truncate',
                    formatter: (value, index) => `TOP${rows.length - index} ${value}`
                },
                axisLine: { lineStyle: { color: colors.grid } },
                axisTick: { show: false }
            },
            tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, formatter: params => { const item = params[0]; return `${item.name}<br/>新增评论：${number(item.value)}`; } },
            series: [{
                type: 'bar',
                data: rows.map(item => ({ value: item[metric] || 0, itemStyle: { color: colors.bar, borderRadius: [0, 5, 5, 0] } })),
                barMaxWidth: 25,
                animationDelay: index => index * 55,
                label: { show: true, position: 'right', color: colors.label, formatter: item => `+${number(item.value)}` },
                emphasis: { focus: 'series', itemStyle: { color: '#93c5fd', shadowBlur: 14, shadowColor: `${colors.bar}99` }, label: { fontWeight: 'bold' } }
            }]
        }, true);
        chart.off('click');
        chart.on('click', params => {
            const item = items.find(row => row.name === params.name || row.video_id === params.name);
            if (!item) return;
            const batch = byId('external-batch').value;
            selected = { ...item, batch_id: batch }; commentPage = 1; loadComments();
            byId('external-detail').scrollIntoView({ behavior: 'smooth', block: 'start' });
        });
    }
    function restartChartHighlight() {
        if (chartHighlightTimer) clearInterval(chartHighlightTimer);
        let index = 0;
        const cycle = () => {
            const list = Object.values(charts);
            if (!list.length) return;
            list.forEach(chart => chart.dispatchAction({ type: 'downplay', seriesIndex: 0 }));
            const chart = list[index % list.length];
            const count = chart.getOption().series?.[0]?.data?.length || 0;
            if (count) {
                const bar = Math.floor(index / list.length) % count;
                chart.dispatchAction({ type: 'highlight', seriesIndex: 0, dataIndex: bar });
            }
            index++;
        };
        chartHighlightTimer = setInterval(cycle, 3200);
    }
    function resizeCharts() { Object.values(charts).forEach(chart => chart.resize()); }
    function syncChartSources(source) {
        ['24h', '3d', '7d'].forEach(period => {
            const label = byId(`external-chart-${period}-source`);
            if (label) label.textContent = `数据来源：${source || '—'} · 新增评论数量`;
        });
    }
    async function loadDramas() {
        const request = ++revision;
        resetDetail();
        byId('external-message').textContent = '正在读取外部数据…';
        byId('external-dramas').replaceChildren();
        byId('external-summary').replaceChildren();
        byId('external-prev').disabled = byId('external-next').disabled = true;
        const batch = byId('external-batch').value;
        if (!batch) { byId('external-message').textContent = '尚无采集批次，请先通过后端导入 CSV。'; pagination('external', 1, 0); return; }
        try {
            const filters = { batch_id: batch, q: byId('external-search').value.trim(), page: 1, page_size: 20 };
            const topFilters = { ...filters, page_size: 10 };
            const [data, top24h, top3d, top7d] = await Promise.all([
                api('dramas', { ...filters, sort, direction, page }),
                api('dramas', { ...topFilters, sort: 'comments_24h' }),
                api('dramas', { ...topFilters, sort: 'comments_3d' }),
                api('dramas', { ...topFilters, sort: 'comments_7d' })
            ]);
            if (request !== revision) return;
            syncChartSources(data.batch.source);
            renderTopChart('external-chart-24h', top24h.items, 'comments_24h');
            renderTopChart('external-chart-3d', top3d.items, 'comments_3d');
            renderTopChart('external-chart-7d', top7d.items, 'comments_7d');
            restartChartHighlight();
            total = data.total;
            for (const [label, key] of [['剧目数', 'dramas'], ['累计评论数', 'total_comments'], ['24小时新增评论', 'comments_24h'], ['3天新增评论', 'comments_3d'], ['7天新增评论', 'comments_7d']]) {
                const card = document.createElement('div'); card.className = 'external-panel bg-[#1e293b] border border-slate-800 rounded-2xl p-6';
                const title = document.createElement('p'); title.className = 'text-sm text-slate-400'; title.textContent = label;
                const value = document.createElement('strong'); value.textContent = number(data.summary[key]); card.append(title, value); byId('external-summary').append(card);
            }
            data.items.forEach(item => row(byId('external-dramas'), [item.video_id, item.name, item.tags || '—', number(item.total_comments), number(item.comments_24h), number(item.comments_3d), number(item.comments_7d), number(item.episodes), date(item.released_at), date(item.latest_comment_at)], () => {
                selected = { ...item, batch_id: batch }; commentPage = 1; loadComments();
                byId('external-detail').scrollIntoView({ behavior: 'smooth', block: 'start' });
            }));
            pagination('external', page, total);
            byId('external-page-input').value = page;
            byId('external-message').textContent = `统计截止：${date(data.batch.cutoff)}（北京时间） · ${total ? '当前筛选结果' : '没有匹配剧目'}`;
        } catch (error) { if (request === revision) byId('external-message').textContent = error.message; }
    }
    function syncSortButtons() {
        document.querySelectorAll('[data-external-sort]').forEach(header => {
            const button = header.querySelector('.external-sort-button');
            const icon = button?.querySelector('i');
            if (!button || !icon) return;
            const active = header.dataset.externalSort === sort;
            icon.className = `fas ${active ? (direction === 'asc' ? 'fa-sort-up' : 'fa-sort-down') : 'fa-sort'}`;
            button.classList.toggle('active', active);
            const label = header.querySelector('span')?.textContent || '';
            button.setAttribute('aria-label', `按${label}${active && direction === 'asc' ? '升序' : '降序'}`);
        });
    }
    async function loadComments() {
        if (!selected) return;
        const request = ++commentRevision, item = selected;
        byId('external-detail').hidden = false;
        byId('external-detail-title').textContent = `${item.name} · ${item.video_id}`;
        byId('external-detail-message').textContent = '正在读取评论…';
        byId('external-comments').replaceChildren(); byId('external-daily').replaceChildren();
        byId('external-comments-prev').disabled = byId('external-comments-next').disabled = true;
        try {
            const data = await api('comments', { batch_id: item.batch_id, video_id: item.video_id, page: commentPage });
            if (request !== commentRevision) return;
            commentTotal = data.total;
            data.items.forEach(c => row(byId('external-comments'), [date(c.commented_at), c.author || '—', c.content, c.region || '—', number(c.likes), number(c.replies), c.comment_id, c.user_id || '—']));
            const max = Math.max(1, ...data.daily.map(d => d.count));
            data.daily.forEach(d => {
                const bar = document.createElement('div'); bar.className = 'external-day';
                const label = document.createElement('span'); label.textContent = d.day;
                const track = document.createElement('div'); const fill = document.createElement('span'); fill.style.width = `${d.count / max * 100}%`; track.append(fill);
                const count = document.createElement('span'); count.textContent = number(d.count);
                bar.append(label, track, count); byId('external-daily').append(bar);
            });
            if (!data.daily.length) byId('external-daily').textContent = '近30天暂无已导入评论';
            byId('external-detail-message').textContent = commentTotal ? `已导入 ${number(commentTotal)} 条评论` : '此剧暂无已导入评论';
            pagination('external-comments', commentPage, commentTotal);
        } catch (error) { if (request === commentRevision) byId('external-detail-message').textContent = error.message; }
    }
    async function loadBatches() {
        revision++; resetDetail();
        byId('external-message').textContent = '正在读取采集批次…';
        try {
            const batches = await api('batches');
            const source = byId('external-source'), previousSource = source.value;
            const sources = [...new Set(batches.map(batch => batch.source))];
            source.replaceChildren();
            sources.forEach(value => { const option = document.createElement('option'); option.value = value; option.textContent = value; source.append(option); });
            if (sources.includes(previousSource)) source.value = previousSource;
            const select = byId('external-batch'), previous = select.value; select.replaceChildren();
            batches.filter(batch => !source.value || batch.source === source.value).forEach(batch => { const option = document.createElement('option'); option.value = String(batch.id); option.textContent = `${batch.source} · ${date(batch.cutoff)}`; select.append(option); });
            if (batches.some(b => String(b.id) === previous)) select.value = previous;
            loaded = true; page = 1; await loadDramas();
        } catch (error) { byId('external-message').textContent = error.message; }
    }
    const triggerSearch = event => { event?.preventDefault(); page = 1; loadDramas(); };
    byId('external-search-form').addEventListener('submit', triggerSearch);
    byId('external-search-button').addEventListener('click', triggerSearch);
    byId('external-batch').addEventListener('change', () => { page = 1; loadDramas(); });
    byId('external-source').addEventListener('change', loadBatches);
    document.querySelectorAll('[data-external-sort]').forEach(header => {
        header.querySelector('.external-sort-button').addEventListener('click', event => {
            event.stopPropagation();
            const next = header.dataset.externalSort;
            direction = sort === next && direction === 'desc' ? 'asc' : sort === next ? 'desc' : 'desc';
            sort = next; page = 1; syncSortButtons(); loadDramas();
        });
    });
    syncSortButtons();
    byId('external-refresh').addEventListener('click', loadBatches);
    byId('external-prev').addEventListener('click', () => { if (page > 1) { page--; loadDramas(); } });
    byId('external-next').addEventListener('click', () => { if (page * 20 < total) { page++; loadDramas(); } });
    byId('external-page-form').addEventListener('submit', event => { event.preventDefault(); const target = Number(byId('external-page-input').value); const pages = Math.max(1, Math.ceil(total / 20)); if (target >= 1 && target <= pages) { page = target; loadDramas(); } });
    byId('external-comments-prev').addEventListener('click', () => { if (commentPage > 1) { commentPage--; loadComments(); } });
    byId('external-comments-next').addEventListener('click', () => { if (commentPage * 20 < commentTotal) { commentPage++; loadComments(); } });
    document.addEventListener('dashboard-external-open', () => { if (!loaded && window.dashboardUser?.role === 'admin') loadBatches(); });
    window.addEventListener('resize', resizeCharts);
    document.getElementById('theme-toggle')?.addEventListener('click', () => requestAnimationFrame(() => {
        Object.entries(charts).forEach(([id, chart]) => { chart.dispose(); delete charts[id]; });
        if (loaded) loadDramas();
    }));
})();