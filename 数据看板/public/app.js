document.addEventListener('dashboard-authenticated', () => {
    const apiBase = window.location.pathname.startsWith('/kanban') ? '/kanban/api' : '/api';
    // State Management
    let state = {
        allDramas: [],
        filteredDramas: [],
        selectedPlatforms: null, // null = all; an empty Set = none
        searchTerm: '',
        summary: {},
        analysisSummary: {}, // Multi-day profile, separate from the selected day's cards.
        trendData: [], // 存储趋势数据
        selectedDrama: null,
        startDate: '',
        endDate: '',
        currentDays: 30,
        sortConfig: { key: 'play_count', direction: 'desc' },
        charts: {},
        pageSize: 20,
        currentPage: 1
    };

    // Initialize request state before init() can invoke fetchData().
    let fetchRevision = 0;

    // Initialize UI
    setupTheme();
    setupModuleNavigation();
    init();

    function setupModuleNavigation() {
        const selector = document.getElementById('module-select');
        const switchModule = module => {
            if ((module === 'accounts' || module === 'external') && window.dashboardUser?.role !== 'admin') return;
            const internal = module === 'internal';
            ['internal', 'external', 'accounts'].forEach(name => {
                document.getElementById(`${name}-module`).hidden = name !== module;
            });
            document.getElementById('external-filter-menu').hidden = module !== 'external';
            if (module !== 'external') document.getElementById('external-filter-menu').open = false;
            selector.value = module;
            if (module === 'external') document.dispatchEvent(new Event('dashboard-external-open'));
            document.querySelector('.date-range').hidden = !internal;
            document.getElementById('current-drama-info').classList.toggle('hidden', !internal || !state.selectedDrama);
            if (internal) requestAnimationFrame(() => {
                Object.values(state.charts).forEach(chart => chart.resize());
            });
        };
        selector.addEventListener('change', event => switchModule(event.target.value));
        document.querySelectorAll('[data-return-internal]').forEach(button => {
            button.addEventListener('click', () => switchModule('internal'));
        });
        switchModule('internal');
    }

    function chartColors() {
        const light = document.documentElement.dataset.theme === 'light';
        return light ? { text: '#334155', surface: '#ffffff', border: '#cbd5e1', muted: '#64748b' } :
            { text: '#f1f5f9', surface: '#1e293b', border: '#475569', muted: '#94a3b8' };
    }

    function setupTheme() {
        const button = document.getElementById('theme-toggle');
        const syncButton = () => {
            const light = document.documentElement.dataset.theme === 'light';
            const label = light ? '浅色模式' : '深色模式';
            const action = light ? '切换深色模式' : '切换浅色模式';
            button.title = action;
            button.setAttribute('aria-label', `当前${label}，${action}`);
            button.setAttribute('aria-pressed', String(light));
            document.getElementById('theme-toggle-icon').className = light ? 'fas fa-moon' : 'fas fa-sun';
        };
        syncButton();
        button.addEventListener('click', () => {
            const theme = document.documentElement.dataset.theme === 'light' ? 'dark' : 'light';
            document.documentElement.dataset.theme = theme;
            try { localStorage.setItem('dashboard-theme', theme); } catch (_) { /* Theme still works without storage. */ }
            syncButton();
            if (state.charts.main) {
                updateMainChart();
                updateRadarChart();
                updateSparklines();
            }
        });
    }

    async function init() {
        try {
            updateDate();
            showLoading(true);
            await fetchData();
            initCharts();
            renderTable();
            renderPagination();
            renderSummary();
            updateSortIcons();
            setupEventListeners();
        } catch (error) {
            console.error('Initialization error:', error);
        } finally {
            showLoading(false);
        }
    }

    function showLoading(show) {
        const loader = document.getElementById('loading-overlay');
        if (show) {
            loader.classList.remove('opacity-0', 'pointer-events-none');
            Object.values(state.charts).forEach(c => c && c.showLoading({
                text: '',
                color: '#3b82f6',
                textColor: chartColors().text,
                maskColor: document.documentElement.dataset.theme === 'light' ? 'rgba(248, 250, 252, 0.6)' : 'rgba(15, 23, 42, 0.4)',
                zlevel: 0
            }));
        } else {
            loader.classList.add('opacity-0', 'pointer-events-none');
            Object.values(state.charts).forEach(c => c && c.hideLoading());
        }
    }

    function updateDate() {
        const now = new Date();
        document.getElementById('current-date').textContent = now.toLocaleDateString('zh-CN', {
            year: 'numeric',
            month: 'long',
            day: 'numeric',
            weekday: 'long'
        });
    }

    async function fetchData() {
        const revision = ++fetchRevision;
        try {
            const dates = new URLSearchParams({ start_date: state.startDate, end_date: state.endDate });
            if (!state.startDate && !state.endDate && state.currentDays > 0) {
                const start = new Date();
                start.setDate(start.getDate() - state.currentDays);
                dates.set('start_date', `${start.getFullYear()}-${String(start.getMonth() + 1).padStart(2, '0')}-${String(start.getDate()).padStart(2, '0')}`);
            }
            const scope = new URLSearchParams(dates);
            if (state.selectedPlatforms !== null) scope.set('platforms', [...state.selectedPlatforms].sort().join(','));
            if (state.searchTerm) scope.set('q', state.searchTerm);
            if (state.selectedDrama) {
                scope.set('drama_id', state.selectedDrama.drama_id);
                scope.set('platform', state.selectedDrama.platform);
            }
            const detailScope = new URLSearchParams(scope);
            if (state.selectedDrama) {
                detailScope.set('record_id', state.selectedDrama.id);
                detailScope.set('start_date', state.selectedDrama.stat_date.slice(0, 10));
                detailScope.set('end_date', state.selectedDrama.stat_date.slice(0, 10));
            }

            const fetchJSON = async (url) => {
                const res = await fetch(url);
                if (res.status === 401) { window.location.reload(); throw new Error('登录已过期'); }
                if (!res.ok) throw new Error(`HTTP error! status: ${res.status}`);
                const contentType = res.headers.get("content-type");
                if (!contentType || !contentType.includes("application/json")) {
                    throw new TypeError("Oops, we haven't got JSON!");
                }
                return await res.json();
            };

            const analysisRequest = fetchJSON(`${apiBase}/summary?${scope}`);
            const [statsRes, summaryRes, trendRes, analysisRes] = await Promise.all([
                fetchJSON(`${apiBase}/dramas?${dates}`),
                state.selectedDrama ? fetchJSON(`${apiBase}/summary?${detailScope}`) : analysisRequest,
                fetchJSON(`${apiBase}/trend?${scope}&days=${state.currentDays}`),
                analysisRequest
            ]);
            if (revision !== fetchRevision) return;

            if (statsRes && statsRes.code === 200) {
                state.allDramas = statsRes.data;
                renderPlatformOptions();
                applyRankingFilters();
            }

            if (summaryRes.code === 200) {
                state.summary = summaryRes.data;
            }
            if (analysisRes.code === 200) state.analysisSummary = analysisRes.data;

            if (trendRes.code === 200) {
                state.trendData = trendRes.data;
            }

            sortDramas(state.sortConfig.key, state.sortConfig.direction);
        } catch (error) {
            console.error('数据加载失败:', error);
        }
    }

    function initCharts() {
        state.charts.dailyComment = echarts.init(document.getElementById('daily-comment-chart'));
        state.charts.weeklyComment = echarts.init(document.getElementById('weekly-comment-chart'));
        state.charts.purchase = echarts.init(document.getElementById('purchase-chart'));
        // 主趋势图
        state.charts.main = echarts.init(document.getElementById('main-trend-chart'));
        updateMainChart();

        // 评分雷达图
        state.charts.radar = echarts.init(document.getElementById('radar-score-chart'));
        updateRadarChart();

        // 微缩图
        state.charts.sparkPlays = echarts.init(document.getElementById('sparkline-plays'));
        state.charts.sparkUV = echarts.init(document.getElementById('sparkline-uv'));
        state.charts.sparkCompletion = echarts.init(document.getElementById('sparkline-completion'));
        state.charts.sparkRetention = echarts.init(document.getElementById('sparkline-retention'));

        updateSparklines();

        window.addEventListener('resize', () => {
            Object.values(state.charts).forEach(chart => chart.resize());
        });
    }

    function escapeHTML(value) {
        return String(value ?? '').replace(/[&<>"']/g, char => ({
            '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'
        }[char]));
    }

    function applyRankingFilters() {
        state.filteredDramas = state.allDramas.filter(drama =>
            (state.selectedPlatforms === null || state.selectedPlatforms.has(drama.platform)) &&
            ((drama.drama_name || '').toLowerCase().includes(state.searchTerm) ||
             String(drama.drama_id || '').toLowerCase().includes(state.searchTerm))
        );
        sortDramas(state.sortConfig.key, state.sortConfig.direction);
        state.currentPage = 1;
    }

    function renderPlatformOptions() {
        const platforms = new Map(state.allDramas.map(drama => [drama.platform, drama.platform_name || drama.platform || 'LOCAL']));
        const options = document.getElementById('platform-options');
        options.replaceChildren();
        [...platforms].sort(([a], [b]) => String(a).localeCompare(String(b))).forEach(([code, name]) => {
            const label = document.createElement('label');
            label.className = 'platform-option';
            const checkbox = document.createElement('input');
            checkbox.type = 'checkbox';
            checkbox.checked = state.selectedPlatforms === null || state.selectedPlatforms.has(code);
            checkbox.addEventListener('change', async () => {
                if (state.selectedPlatforms === null) state.selectedPlatforms = new Set(platforms.keys());
                if (checkbox.checked) state.selectedPlatforms.add(code);
                else state.selectedPlatforms.delete(code);
                applyRankingFilters();
                updateTableAndPagination();
                updatePlatformLabel(platforms);
                await refreshAnalysis(true);
            });
            const text = document.createElement('span');
            text.textContent = name;
            label.append(checkbox, text);
            options.append(label);
        });
        updatePlatformLabel(platforms);
    }

    function updatePlatformLabel(platforms) {
        const selected = [...platforms.keys()].filter(code => state.selectedPlatforms === null || state.selectedPlatforms.has(code));
        const label = state.selectedPlatforms === null ? '全部平台' :
            selected.length === 1 ? platforms.get(selected[0]) : `已选 ${selected.length} 个平台`;
        document.getElementById('platform-filter-label').textContent = label;
        document.getElementById('platform-selection-status').textContent = `当前日期范围共 ${platforms.size} 个平台，已选 ${selected.length} 个`;
    }

    async function refreshAnalysis(clearDrama = false) {
        if (clearDrama) {
            state.selectedDrama = null;
            document.getElementById('current-drama-info').classList.add('hidden');
        }
        showLoading(true);
        try {
            await fetchData();
            updateTableAndPagination();
            renderSummary();
            updateMainChart();
            updateRadarChart();
            updateSparklines();
        } finally { showLoading(false); }
    }

    function updateMainChart() {
        const scopeLabel = state.selectedDrama ? `${state.selectedDrama.platform_name || state.selectedDrama.platform} · ${state.selectedDrama.drama_name}` :
            state.selectedPlatforms === null ? '全部平台' : `所选 ${state.selectedPlatforms.size} 个平台`;
        const period = state.startDate || state.endDate ? `${state.startDate || '起点'} 至 ${state.endDate || '至今'}` :
            state.currentDays > 0 ? `最近 ${state.currentDays} 天` : '全部历史';
        document.getElementById('analysis-scope-label').textContent = `${scopeLabel} · ${period} · 按日展示，不限定所选明细当天`;
        const data = formatTrendData(state.trendData);

        const option = {
            backgroundColor: 'transparent',
            tooltip: {
                trigger: 'axis',
                backgroundColor: chartColors().surface,
                borderColor: chartColors().border,
                textStyle: { color: chartColors().text, fontFamily: 'PingFang SC' }
            },
            legend: {
                textStyle: { color: chartColors().text, fontWeight: 'bold' },
                bottom: 0
            },
            grid: { top: '12%', left: '3%', right: '3%', bottom: '15%', containLabel: true },
            xAxis: {
                type: 'category',
                data: data.dates,
                axisLine: { lineStyle: { color: chartColors().border } },
                axisLabel: { color: chartColors().text, fontWeight: 'bold', fontSize: 11 }
            },
            yAxis: [
                {
                    type: 'value',
                    name: '播放量 / UV',
                    nameTextStyle: { color: chartColors().text, fontWeight: 'bold', padding: [0, 0, 10, 0], fontSize: 12 },
                    splitLine: { lineStyle: { color: chartColors().border } },
                    axisLabel: { color: chartColors().text, fontWeight: 'bold' }
                },
                {
                    type: 'value',
                    name: '百分比',
                    nameTextStyle: { color: chartColors().text, fontWeight: 'bold', padding: [0, 0, 10, 0], fontSize: 12 },
                    min: 0,
                    max: 100,
                    axisLabel: { formatter: '{value}%', color: chartColors().text, fontWeight: 'bold' },
                    splitLine: { show: false }
                }
            ],
            series: [
                {
                    name: '播放次数',
                    type: 'bar',
                    data: data.plays,
                    itemStyle: { color: '#3b82f6', borderRadius: [4, 4, 0, 0] }
                },
                {
                    name: '独立用户 (UV)',
                    type: 'line',
                    smooth: true,
                    data: data.uv,
                    itemStyle: { color: '#10b981' },
                    lineStyle: { width: 3 }
                },
                {
                    name: '完播率',
                    type: 'line',
                    yAxisIndex: 1,
                    smooth: true,
                    data: data.completion,
                    itemStyle: { color: '#f59e0b' },
                    lineStyle: { width: 3 }
                }
            ]
        };
        state.charts.main.setOption(option);
        updateEngagementCharts();
    }

    function updateEngagementCharts() {
        const data = state.trendData || [];
        const metrics = [
            { chart: 'dailyComment', key: 'd1_comment_count', name: '当日评论', color: '#818cf8', type: 'bar' },
            { chart: 'weeklyComment', key: 'd7_comment_count', name: '7日评论', color: '#a78bfa', type: 'line' },
            { chart: 'purchase', key: 'buy_count', name: '购买数', color: '#fbbf24', type: 'bar' }
        ];
        metrics.forEach(metric => {
            state.charts[metric.chart].setOption({
                backgroundColor: 'transparent',
                tooltip: {
                    trigger: 'axis',
                    backgroundColor: chartColors().surface,
                    borderColor: chartColors().border,
                    textStyle: { color: chartColors().text },
                    valueFormatter: value => Number(value).toLocaleString()
                },
                grid: { top: 40, left: 12, right: 16, bottom: 20, containLabel: true },
                xAxis: {
                    type: 'category',
                    data: data.map(item => item.stat_date.slice(0, 10)),
                    axisLine: { lineStyle: { color: chartColors().border } },
                    axisLabel: { color: chartColors().text, formatter: value => value.slice(5) }
                },
                yAxis: {
                    type: 'value', min: 0, minInterval: 1,
                    axisLabel: { color: chartColors().text },
                    splitLine: { lineStyle: { color: chartColors().border, type: 'dashed' } }
                },
                graphic: data.length ? [] : [{
                    type: 'text', left: 'center', top: 'middle',
                    style: { text: '当前范围暂无数据', fill: chartColors().muted, fontSize: 13 }
                }],
                series: [{
                    name: metric.name, type: metric.type,
                    data: data.map(item => Number(item[metric.key]) || 0),
                    barMaxWidth: 36,
                    itemStyle: { color: metric.color, borderRadius: [4, 4, 0, 0] },
                    lineStyle: { width: 3 },
                    symbolSize: 7,
                    areaStyle: metric.type === 'line' ? { opacity: 0.12 } : undefined
                }]
            }, true);
        });
    }

    function formatTrendData(rawTrend) {
        if (!rawTrend || rawTrend.length === 0) {
            return { dates: [], plays: [], uv: [], completion: [], retention: [], conversion: [] };
        }
        return {
            dates: rawTrend.map(d => new Date(d.stat_date).toLocaleDateString('zh-CN', { month: 'numeric', day: 'numeric' })),
            plays: rawTrend.map(d => d.play_count || 0),
            uv: rawTrend.map(d => d.uv || 0),
            completion: rawTrend.map(d => (d.complete_rate || 0).toFixed(1)),
            retention: rawTrend.map(d => (d.d1_retention_rate || 0).toFixed(1)),
            conversion: rawTrend.map(d => (d.recommend_convert_rate || 0).toFixed(1))
        };
    }

    function updateRadarChart() {
        const drama = state.analysisSummary;

        const option = {
            radar: {
                indicator: [
                    { name: '完播率', max: 100 },
                    { name: '留存率', max: 100 },
                    { name: '转化率', max: 100 },
                    { name: '非跳出率', max: 100 },
                    { name: '平均观看秒数', max: Math.max(150, drama.avg_watch_second || 0) }
                ],
                axisName: {
                    color: chartColors().text,
                    fontSize: 13,
                    fontWeight: 'bold',
                    fontFamily: 'PingFang SC',
                    backgroundColor: chartColors().surface,
                    borderRadius: 4,
                    padding: [4, 10]
                },
                splitArea: { show: false },
                axisLine: { lineStyle: { color: chartColors().border } },
                splitLine: { lineStyle: { color: chartColors().border } }
            },
            series: [{
                type: 'radar',
                data: [{
                    value: [
                        drama.complete_rate || 0,
                        drama.d1_retention_rate || 0,
                        drama.recommend_convert_rate || 0,
                        (state.trendData.length ? 100 - (drama.jump_rate || 0) : 0),
                        drama.avg_watch_second || 0
                    ],
                    name: '表现评分',
                    areaStyle: { color: 'rgba(59, 130, 246, 0.3)' },
                    lineStyle: { color: '#3b82f6', width: 3 },
                    itemStyle: { color: '#3b82f6' }
                }]
            }]
        };
        state.charts.radar.setOption(option);
    }

    function updateSparklines() {
        const sparkOption = (color, data) => ({
            grid: { top: 0, bottom: 0, left: 0, right: 0 },
            xAxis: { type: 'category', show: false },
            yAxis: { type: 'value', show: false },
            series: [{
                type: 'line',
                data: data,
                smooth: true,
                showSymbol: false,
                lineStyle: { color: color, width: 2 },
                areaStyle: {
                    color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
                        { offset: 0, color: color + '33' },
                        { offset: 1, color: color + '00' }
                    ])
                }
            }]
        });

        // 使用真实趋势数据的后 10 条
        const data = state.trendData.slice(-10);
        const plays = data.length ? data.map(d => d.play_count || 0) : [0];
        const uv = data.length ? data.map(d => d.uv || 0) : [0];
        const completion = data.length ? data.map(d => d.complete_rate || 0) : [0];
        const retention = data.length ? data.map(d => d.d1_retention_rate || 0) : [0];

        state.charts.sparkPlays.setOption(sparkOption('#3b82f6', plays));
        state.charts.sparkUV.setOption(sparkOption('#10b981', uv));
        state.charts.sparkCompletion.setOption(sparkOption('#f59e0b', completion));
        state.charts.sparkRetention.setOption(sparkOption('#f43f5e', retention));
    }

    function renderSummary() {
        const data = state.summary;

        // 更新时间维度汇总标签
        const periodLabel = document.getElementById('summary-period-label');
        if (state.startDate || state.endDate) {
            periodLabel.textContent = `当前时段：${state.startDate || '起点'} 至 ${state.endDate || '至今'}`;
            periodLabel.classList.remove('text-slate-500');
            periodLabel.classList.add('text-blue-300');
        } else {
            periodLabel.textContent = state.currentDays > 0 ? `当前显示：最近 ${state.currentDays} 天` : '当前显示：历史累计';
            periodLabel.classList.remove('text-blue-300');
            periodLabel.classList.add('text-slate-500');
        }

        if (state.selectedDrama) periodLabel.textContent = `单条明细：${state.selectedDrama.stat_date.slice(0, 10)}`;
        const scopeLabel = state.selectedDrama ? `${state.selectedDrama.platform_name || state.selectedDrama.platform} · ${state.selectedDrama.drama_name}` :
            state.selectedPlatforms === null ? '全部平台' : `所选 ${state.selectedPlatforms.size} 个平台`;
        periodLabel.textContent += ` · ${scopeLabel}${state.searchTerm ? ' · 搜索结果' : ''}`;
        animateValue('total-plays', data.play_count || 0);
        animateValue('total-uv', data.uv || 0);

        const completion = state.selectedDrama ? data.complete_rate : (data.complete_rate || 0);
        const retention = state.selectedDrama ? data.d1_retention_rate : (data.d1_retention_rate || 0);

        document.getElementById('avg-completion').textContent = (completion || 0).toFixed(1) + '%';
        document.getElementById('avg-retention').textContent = (retention || 0).toFixed(1) + '%';
    }

    function animateValue(id, value) {
        const obj = document.getElementById(id);
        const start = parseInt(obj.textContent.replace(/,/g, '')) || 0;
        const duration = 1000;
        let startTimestamp = null;

        const step = (timestamp) => {
            if (!startTimestamp) startTimestamp = timestamp;
            const progress = Math.min((timestamp - startTimestamp) / duration, 1);
            const current = Math.floor(progress * (value - start) + start);
            obj.textContent = current.toLocaleString();
            if (progress < 1) {
                window.requestAnimationFrame(step);
            }
        };
        window.requestAnimationFrame(step);
    }

    function renderTable() {
        const tbody = document.getElementById('drama-table-body');
        if (!state.filteredDramas.length) {
            tbody.innerHTML = '<tr><td colspan="16" class="px-6 py-10 text-center text-slate-500 italic">当前日期、平台或搜索条件下暂无数据</td></tr>';
            document.getElementById('total-count').textContent = '0';
            document.getElementById('page-range').textContent = '0-0';
            return;
        }

        const startIndex = (state.currentPage - 1) * state.pageSize;
        const endIndex = Math.min(startIndex + state.pageSize, state.filteredDramas.length);
        const pageData = state.filteredDramas.slice(startIndex, endIndex);

        document.getElementById('total-count').textContent = state.filteredDramas.length;
        document.getElementById('page-range').textContent = `${startIndex + 1}-${endIndex}`;

        tbody.innerHTML = pageData.map(drama => `
            <tr class="group cursor-pointer transition-all ${state.selectedDrama?.id === drama.id ? 'bg-blue-500/10 border-l-4 border-blue-500' : ''}" data-record-id="${drama.id}">
                <td class="px-6 py-4">
                    <span class="px-2 py-1 rounded text-[10px] font-bold uppercase ${drama.platform?.includes('2048') ? 'bg-indigo-500/20 text-indigo-400 border border-indigo-500/30' : 'bg-slate-700 text-slate-400'}">
                        ${escapeHTML(drama.platform_name || drama.platform || 'LOCAL')}
                    </span>
                </td>
                <td class="px-6 py-4 text-xs font-medium font-mono text-slate-500">${drama.drama_id}</td>
                <td class="px-6 py-4 cursor-pointer drama-name-cell min-w-[250px]" data-id="${escapeHTML(drama.drama_id)}" data-platform="${escapeHTML(drama.platform)}">
                    <div class="text-sm font-semibold text-slate-200 group-hover:text-blue-400 transition-colors whitespace-nowrap">${drama.drama_name || '未命名'}</div>
                </td>
                <td class="px-6 py-4 text-right text-sm font-medium text-slate-300 data-font">${(drama.play_count || 0).toLocaleString()}</td>
                <td class="px-6 py-4 text-right text-sm font-bold text-indigo-300 data-font">${(drama.d1_comment_count || 0).toLocaleString()}</td>
                <td class="px-6 py-4 text-right text-sm font-medium text-indigo-300/60 data-font">${(drama.d7_comment_count || 0).toLocaleString()}</td>
                <td class="px-6 py-4 text-right text-sm font-medium text-slate-300 data-font">${(drama.follow_count || 0).toLocaleString()}</td>
                <td class="px-6 py-4 text-right text-sm font-medium text-slate-300 data-font">${(drama.avg_watch_second || 0).toFixed(1)}s</td>
                <td class="px-6 py-4 text-right">
                    <div class="flex items-center justify-end gap-2">
                        <div class="w-12 bg-slate-800 h-1.5 rounded-full overflow-hidden">
                            <div class="bg-blue-500 h-full" style="width: ${drama.complete_rate || 0}%"></div>
                        </div>
                        <span class="text-xs font-semibold text-slate-400 w-10 data-font">${(drama.complete_rate || 0).toFixed(1)}%</span>
                    </div>
                </td>
                <td class="px-6 py-4 text-right text-sm font-medium text-rose-400 data-font">${(drama.jump_rate || 0).toFixed(1)}%</td>
                <td class="px-6 py-4 text-right text-sm font-semibold text-slate-300 data-font">${(drama.d1_retention_rate || 0).toFixed(1)}%</td>
                <td class="px-6 py-4 text-right text-sm font-semibold text-slate-400 data-font">${(drama.d7_retention_rate || 0).toFixed(1)}%</td>
                <td class="px-6 py-4 text-right text-sm font-semibold text-slate-300 data-font">${(drama.recommend_convert_rate || 0).toFixed(1)}%</td>
                <td class="px-6 py-4 text-right text-sm font-bold text-amber-400 data-font">${(drama.buy_count || 0).toLocaleString()}</td>
                <td class="px-6 py-4 text-right text-sm font-medium text-slate-300 data-font">${(drama.uv || 0).toLocaleString()}</td>
                <td class="px-6 py-4 text-right text-xs font-medium text-slate-500 data-font">${new Date(drama.stat_date).toLocaleDateString('zh-CN')}</td>
            </tr>
        `).join('');

        tbody.querySelectorAll('tr[data-record-id]').forEach(row => {
            row.addEventListener('click', () => {
                handleDrillDown(row.dataset.recordId);
            });
        });
    }

    function renderPagination() {
        const totalPages = Math.ceil(state.filteredDramas.length / state.pageSize);
        const container = document.getElementById('pagination-controls');
        container.innerHTML = '';
        const jumpInput = document.getElementById('page-jump-input');
        document.getElementById('total-pages').textContent = totalPages;
        jumpInput.max = Math.max(1, totalPages);
        jumpInput.value = totalPages ? state.currentPage : '';
        jumpInput.disabled = totalPages === 0;
        document.getElementById('page-jump-button').disabled = totalPages === 0;

        if (totalPages <= 1) return;

        // Previous button
        const prevBtn = createPageBtn('<i class="fas fa-chevron-left"></i>', state.currentPage > 1, () => {
            state.currentPage--;
            updateTableAndPagination();
        });
        container.appendChild(prevBtn);

        // Page numbers
        let startPage = Math.max(1, state.currentPage - 2);
        let endPage = Math.min(totalPages, startPage + 4);
        if (endPage - startPage < 4) startPage = Math.max(1, endPage - 4);

        for (let i = startPage; i <= endPage; i++) {
            const pageBtn = createPageBtn(i, true, () => {
                state.currentPage = i;
                updateTableAndPagination();
            }, i === state.currentPage);
            container.appendChild(pageBtn);
        }

        // Next button
        const nextBtn = createPageBtn('<i class="fas fa-chevron-right"></i>', state.currentPage < totalPages, () => {
            state.currentPage++;
            updateTableAndPagination();
        });
        container.appendChild(nextBtn);
    }

    function createPageBtn(content, enabled, onClick, active = false) {
        const btn = document.createElement('button');
        btn.innerHTML = content;
        btn.className = `px-3 py-1 rounded-lg text-xs font-medium transition-all ${
            active ? 'bg-blue-600 text-white shadow-lg shadow-blue-500/20' :
                enabled ? 'bg-slate-800 text-slate-400 hover:bg-slate-700 hover:text-white' :
                    'bg-slate-900 text-slate-600 cursor-not-allowed'
        }`;
        if (enabled && !active) btn.onclick = onClick;
        return btn;
    }

    function updateTableAndPagination() {
        renderTable();
        renderPagination();
        updateSortIcons();
    }

    function updateSortIcons() {
        const headers = document.querySelectorAll('th[data-sort]');
        headers.forEach(th => {
            const icon = th.querySelector('i');
            const key = th.dataset.sort;

            if (state.sortConfig.key === key) {
                icon.className = `fas fa-sort-${state.sortConfig.direction === 'asc' ? 'up' : 'down'} text-[10px] opacity-100 text-blue-500`;
                th.classList.add('text-white');
            } else {
                icon.className = 'fas fa-sort text-[10px] opacity-20 group-hover/sort:opacity-50 transition-opacity';
                th.classList.remove('text-white');
            }
        });
    }

    async function handleDrillDown(recordID) {
        const drama = state.allDramas.find(d => String(d.id) === String(recordID));
        if (!drama) return;

        showLoading(true);
        if (state.selectedDrama?.id === drama.id) {
            // 取消选中，返回全局数据
            state.selectedDrama = null;
            document.getElementById('current-drama-info').classList.add('hidden');
        } else {
            // 选中单剧
            state.selectedDrama = drama;
            syncExportScope();
            document.getElementById('current-drama-info').classList.remove('hidden');
            document.getElementById('selected-drama-name').textContent = `${drama.platform_name || drama.platform} · ${drama.drama_name} · ${drama.stat_date.slice(0, 10)}`;
        }

        await fetchData();

        updateTableAndPagination();
        renderSummary();
        updateMainChart();
        updateRadarChart();
        updateSparklines();
        showLoading(false);

        window.scrollTo({ top: 0, behavior: 'smooth' });
    }

    function setupEventListeners() {
        setupExport();
        document.getElementById('page-jump-form').addEventListener('submit', event => {
            event.preventDefault();
            const input = document.getElementById('page-jump-input');
            const totalPages = Math.ceil(state.filteredDramas.length / state.pageSize);
            const page = Number(input.value);
            if (!Number.isInteger(page) || page < 1 || page > totalPages) {
                input.setCustomValidity(`请输入 1 至 ${Math.max(1, totalPages)} 的整数页码`);
                input.reportValidity();
                return;
            }
            input.setCustomValidity('');
            state.currentPage = page;
            updateTableAndPagination();
        });
        document.getElementById('page-jump-input').addEventListener('input', event => {
            event.target.setCustomValidity('');
        });
        const setPlatforms = async selection => {
            state.selectedPlatforms = selection;
            applyRankingFilters();
            renderPlatformOptions();
            updateTableAndPagination();
            await refreshAnalysis(true);
        };
        document.getElementById('platform-select-all').addEventListener('click', () => setPlatforms(null));
        document.getElementById('platform-clear-all').addEventListener('click', () => setPlatforms(new Set()));
        document.addEventListener('click', event => {
            const menu = document.getElementById('platform-filter');
            if (!menu.contains(event.target)) menu.open = false;
        });
        document.getElementById('platform-filter').addEventListener('keydown', event => {
            if (event.key === 'Escape') {
                event.currentTarget.open = false;
                event.currentTarget.querySelector('summary').focus();
            }
        });
        // Date Range Selection
        const startDateInput = document.getElementById('start-date');
        const endDateInput = document.getElementById('end-date');

        const handleDateChange = async () => {
            const start = startDateInput.value;
            const end = endDateInput.value;

            // 强制约束逻辑：
            if (start) {
                // 右边（结束日期）的最小值必须大于等于左边（起始日期）
                endDateInput.min = start;
                // 如果当前结束日期小于新选的起始日期，则重置结束日期为起始日期
                if (end && end < start) {
                    endDateInput.value = start;
                }
            }

            if (endDateInput.value) {
                // 左边（起始日期）的最大值必须小于等于右边（结束日期）
                startDateInput.max = endDateInput.value;
            }

            state.startDate = startDateInput.value;
            state.endDate = endDateInput.value;

            showLoading(true);
            await fetchData();
            updateTableAndPagination();
            renderSummary();
            updateMainChart();
            updateRadarChart();
            updateSparklines();
            showLoading(false);
        };

        startDateInput.addEventListener('change', handleDateChange);
        endDateInput.addEventListener('change', handleDateChange);

        // Page Size Selection
        document.getElementById('page-size-select').addEventListener('change', (e) => {
            state.pageSize = parseInt(e.target.value);
            state.currentPage = 1;
            updateTableAndPagination();
        });

        let searchTimer;
        document.getElementById('drama-search').addEventListener('input', (e) => {
            state.searchTerm = e.target.value.toLowerCase().trim();
            applyRankingFilters();
            updateTableAndPagination();
            clearTimeout(searchTimer);
            searchTimer = setTimeout(() => refreshAnalysis(true), 300);
        });

        document.querySelectorAll('th[data-sort]').forEach(th => {
            th.addEventListener('click', () => {
                const key = th.dataset.sort;
                const direction = state.sortConfig.key === key && state.sortConfig.direction === 'desc' ? 'asc' : 'desc';
                sortDramas(key, direction);
                updateTableAndPagination();
            });
        });

        document.getElementById('reset-btn').addEventListener('click', async (e) => {
            e.stopPropagation();
            state.selectedDrama = null;
            syncExportScope();
            document.getElementById('current-drama-info').classList.add('hidden');
            showLoading(true);
            await fetchData(); // 重新获取全局趋势
            updateTableAndPagination();
            renderSummary();
            updateMainChart();
            updateRadarChart();
            updateSparklines();
            showLoading(false);
        });

        // Trend Filter Buttons
        document.querySelectorAll('#trend-filter-btns .filter-btn').forEach(btn => {
            btn.addEventListener('click', async () => {
                const days = parseInt(btn.dataset.days);
                state.currentDays = days;

                // Update UI active state
                document.querySelectorAll('#trend-filter-btns .filter-btn').forEach(b => {
                    b.classList.remove('bg-blue-600', 'text-white', 'shadow-lg', 'shadow-blue-500/20');
                    b.classList.add('bg-slate-800', 'text-slate-400');
                });
                btn.classList.add('bg-blue-600', 'text-white', 'shadow-lg', 'shadow-blue-500/20');
                btn.classList.remove('bg-slate-800', 'text-slate-400');

                showLoading(true);
                await fetchData();
                updateTableAndPagination();
                renderSummary();
                updateRadarChart();
                updateMainChart();
                updateSparklines();
                showLoading(false);
            });
        });

    }

    async function setupExport() {
        const menu = document.getElementById('internal-export-menu');
        const fieldsBox = document.getElementById('export-fields');
        const response = await fetch(`${apiBase}/export/fields`);
        if (!response.ok) return;
        const result = await response.json();
        result.data.forEach(field => {
            const label = document.createElement('label'); label.className = 'export-field';
            const input = document.createElement('input'); input.type = 'checkbox'; input.value = field.key; input.checked = ['platform', 'drama_id', 'drama_name', 'complete_rate', 'jump_rate', 'stat_date'].includes(field.key);
            label.append(input, document.createTextNode(field.label)); fieldsBox.append(label);
        });
        document.getElementById('export-data-button').addEventListener('click', () => {
            const selected = [...fieldsBox.querySelectorAll('input:checked')].map(input => input.value);
            const message = document.getElementById('export-message');
            if (!selected.length) { message.textContent = '请至少选择一个字段'; return; }
            const params = new URLSearchParams({ fields: selected.join(','), format: document.querySelector('input[name="export-format"]:checked').value, start_date: state.startDate, end_date: state.endDate, q: state.searchTerm });
            if (state.selectedPlatforms !== null) params.set('platforms', [...state.selectedPlatforms].sort().join(','));
            const selectedRow = state.selectedDrama ? document.querySelector(`tr[data-record-id="${CSS.escape(String(state.selectedDrama.id))}"]`) : null;
            const selectedDrama = state.selectedDrama || (selectedRow ? state.allDramas.find(drama => String(drama.id) === selectedRow.dataset.recordId) : null);
            if (selectedDrama) {
                params.set('drama_id', selectedDrama.drama_id);
                params.set('platform', selectedDrama.platform);
                message.textContent = `正在导出：${selectedDrama.drama_name || selectedDrama.drama_id}`;
            }
            const link = document.createElement('a'); link.href = `${apiBase}/export/drama-stats?${params}`; link.click(); message.textContent = '导出已开始';
        });
        menu.addEventListener('toggle', () => { if (!menu.open) return; });
        syncExportScope();
    }

    function syncExportScope() {
        const scope = document.getElementById('export-scope');
        if (!scope) return;
        scope.textContent = state.selectedDrama
            ? `当前范围：${state.selectedDrama.platform_name || state.selectedDrama.platform} · ${state.selectedDrama.drama_name || state.selectedDrama.drama_id} · 当前日期范围`
            : '当前范围：全部已筛选数据';
    }

    function sortDramas(key, direction) {
        state.sortConfig = { key, direction };
        state.filteredDramas.sort((a, b) => {
            let v1 = a[key];
            let v2 = b[key];

            // 处理数值或日期类型
            if (key.includes('rate') || key.includes('count') || key === 'uv' || key === 'avg_watch_second' || key === 'id') {
                v1 = parseFloat(v1) || 0;
                v2 = parseFloat(v2) || 0;
            } else if (key === 'stat_date') {
                v1 = new Date(v1).getTime();
                v2 = new Date(v2).getTime();
            } else {
                // 处理字符串类型
                v1 = (v1 || '').toString().toLowerCase();
                v2 = (v2 || '').toString().toLowerCase();
            }

            if (v1 < v2) return direction === 'asc' ? -1 : 1;
            if (v1 > v2) return direction === 'asc' ? 1 : -1;
            return 0;
        });
    }
});