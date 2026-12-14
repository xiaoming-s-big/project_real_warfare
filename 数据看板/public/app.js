document.addEventListener('DOMContentLoaded', () => {
    // State Management
    let state = {
        allDramas: [],
        filteredDramas: [],
        summary: {},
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

    // Initialize UI
    init();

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
                textColor: '#fff',
                maskColor: 'rgba(15, 23, 42, 0.4)',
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
        try {
            const dramaParam = state.selectedDrama ? `drama_id=${state.selectedDrama.drama_id}&` : '';
            const dateParams = `start_date=${state.startDate}&end_date=${state.endDate}&`;

            const fetchJSON = async (url) => {
                const res = await fetch(url);
                if (!res.ok) throw new Error(`HTTP error! status: ${res.status}`);
                const contentType = res.headers.get("content-type");
                if (!contentType || !contentType.includes("application/json")) {
                    throw new TypeError("Oops, we haven't got JSON!");
                }
                return await res.json();
            };

            const [statsRes, summaryRes, trendRes] = await Promise.all([
                fetchJSON(`/api/dramas?${dateParams}`),
                fetchJSON(`/api/summary?${dramaParam}${dateParams}`),
                fetchJSON(`/api/trend?${dramaParam}${dateParams}days=${state.currentDays}`)
            ]);

            if (statsRes && statsRes.code === 200) {
                state.allDramas = statsRes.data;
                state.filteredDramas = [...state.allDramas];
            }

            if (summaryRes.code === 200) {
                state.summary = summaryRes.data;
            }

            if (trendRes.code === 200) {
                state.trendData = trendRes.data;
            }

            sortDramas(state.sortConfig.key, state.sortConfig.direction);
        } catch (error) {
            console.error('数据加载失败:', error);
        }
    }

    function initCharts() {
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

    function updateMainChart() {
        const data = formatTrendData(state.trendData);

        const option = {
            backgroundColor: 'transparent',
            tooltip: {
                trigger: 'axis',
                backgroundColor: '#1e293b',
                borderColor: '#334155',
                textStyle: { color: '#f8fafc', fontFamily: 'PingFang SC' }
            },
            legend: {
                textStyle: { color: '#f1f5f9', fontWeight: 'bold' },
                bottom: 0
            },
            grid: { top: '12%', left: '3%', right: '3%', bottom: '15%', containLabel: true },
            xAxis: {
                type: 'category',
                data: data.dates,
                axisLine: { lineStyle: { color: '#475569' } },
                axisLabel: { color: '#f1f5f9', fontWeight: 'bold', fontSize: 11 }
            },
            yAxis: [
                {
                    type: 'value',
                    name: '播放量 / UV',
                    nameTextStyle: { color: '#ffffff', fontWeight: 'bold', padding: [0, 0, 10, 0], fontSize: 12 },
                    splitLine: { lineStyle: { color: '#1e293b' } },
                    axisLabel: { color: '#f1f5f9', fontWeight: 'bold' }
                },
                {
                    type: 'value',
                    name: '百分比',
                    nameTextStyle: { color: '#ffffff', fontWeight: 'bold', padding: [0, 0, 10, 0], fontSize: 12 },
                    min: 0,
                    max: 100,
                    axisLabel: { formatter: '{value}%', color: '#f1f5f9', fontWeight: 'bold' },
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
        const drama = state.selectedDrama || {
            complete_rate: state.summary.complete_rate || 0,
            d1_retention_rate: state.summary.d1_retention_rate || 0,
            recommend_convert_rate: 5,
            jump_rate: 35,
            avg_watch_second: 80
        };

        const option = {
            radar: {
                indicator: [
                    { name: '完播率', max: 100 },
                    { name: '留存率', max: 100 },
                    { name: '转化率', max: 20 },
                    { name: '互动性', max: 100 },
                    { name: '内容深度', max: 150 }
                ],
                axisName: {
                    color: '#ffffff',
                    fontSize: 13,
                    fontWeight: 'bold',
                    fontFamily: 'PingFang SC',
                    backgroundColor: 'rgba(30, 41, 59, 0.9)',
                    borderRadius: 4,
                    padding: [4, 10]
                },
                splitArea: { show: false },
                axisLine: { lineStyle: { color: '#475569' } },
                splitLine: { lineStyle: { color: '#334155' } }
            },
            series: [{
                type: 'radar',
                data: [{
                    value: [
                        drama.complete_rate || 0,
                        drama.d1_retention_rate || 0,
                        drama.recommend_convert_rate || 0,
                        100 - (drama.jump_rate || 0),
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
        const data = state.selectedDrama || state.summary;

        // 更新时间维度汇总标签
        const periodLabel = document.getElementById('summary-period-label');
        if (state.startDate || state.endDate) {
            periodLabel.textContent = `当前时段：${state.startDate || '起点'} 至 ${state.endDate || '至今'}`;
            periodLabel.classList.remove('text-slate-500');
            periodLabel.classList.add('text-blue-300');
        } else {
            periodLabel.textContent = '当前显示：全站历史累计';
            periodLabel.classList.remove('text-blue-300');
            periodLabel.classList.add('text-slate-500');
        }

        animateValue('total-plays', state.selectedDrama ? data.play_count : (data.play_count || 0));
        animateValue('total-uv', state.selectedDrama ? data.uv : (data.uv || 0));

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
            tbody.innerHTML = '<tr><td colspan="16" class="px-6 py-10 text-center text-slate-500 italic">暂无数据 (请检查后端同步是否成功)</td></tr>';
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
            <tr class="group transition-all ${state.selectedDrama?.drama_id === drama.drama_id ? 'bg-blue-500/10 border-l-4 border-blue-500' : ''}" data-id="${drama.drama_id}">
                <td class="px-6 py-4">
                    <span class="px-2 py-1 rounded text-[10px] font-bold uppercase ${drama.platform?.includes('2048') ? 'bg-indigo-500/20 text-indigo-400 border border-indigo-500/30' : 'bg-slate-700 text-slate-400'}">
                        ${drama.platform || 'LOCAL'}
                    </span>
                </td>
                <td class="px-6 py-4 text-xs font-medium font-mono text-slate-500">${drama.drama_id}</td>
                <td class="px-6 py-4 cursor-pointer drama-name-cell min-w-[250px]" data-id="${drama.drama_id}">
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

        tbody.querySelectorAll('.drama-name-cell').forEach(cell => {
            cell.addEventListener('click', (e) => {
                e.stopPropagation();
                handleDrillDown(cell.dataset.id);
            });
        });
    }

    function renderPagination() {
        const totalPages = Math.ceil(state.filteredDramas.length / state.pageSize);
        const container = document.getElementById('pagination-controls');
        container.innerHTML = '';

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

    async function handleDrillDown(id) {
        const drama = state.allDramas.find(d => d.drama_id === id);

        showLoading(true);
        if (state.selectedDrama?.drama_id === id) {
            // 取消选中，返回全局数据
            state.selectedDrama = null;
            document.getElementById('current-drama-info').classList.add('hidden');
        } else {
            // 选中单剧
            state.selectedDrama = drama;
            document.getElementById('current-drama-info').classList.remove('hidden');
            document.getElementById('selected-drama-name').textContent = drama.drama_name;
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

        document.getElementById('drama-search').addEventListener('input', (e) => {
            const term = e.target.value.toLowerCase();
            state.filteredDramas = state.allDramas.filter(d =>
                (d.drama_name || '').toLowerCase().includes(term) || (d.drama_id || '').toString().includes(term)
            );
            state.currentPage = 1;
            updateTableAndPagination();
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
                updateMainChart();
                updateSparklines();
                showLoading(false);
            });
        });

        // Deduplicate Data
        document.getElementById('dedupe-btn').addEventListener('click', async () => {
            if (!confirm('确定要清理数据库中的重复数据吗？这会保留每部剧集每天最新的一条记录。')) return;

            const btn = document.getElementById('dedupe-btn');
            const icon = btn.querySelector('i');
            icon.classList.add('fa-spin');
            btn.disabled = true;

            try {
                const res = await fetch('/api/deduplicate', { method: 'POST' }).then(r => r.json());
                if (res.code === 200) {
                    alert('去重成功！已清理多余数据并重置缓存。');
                    await fetchData();
                    updateTableAndPagination();
                    renderSummary();
                    updateMainChart();
                    updateRadarChart();
                } else {
                    alert('去重失败：' + res.msg);
                }
            } catch (err) {
                alert('操作出错：' + err.message);
            } finally {
                icon.classList.remove('fa-spin');
                btn.disabled = false;
            }
        });

        // External Sync
        document.getElementById('ext-sync-btn').addEventListener('click', async () => {
            const btn = document.getElementById('ext-sync-btn');
            const icon = btn.querySelector('i');

            if (!confirm('确定要从外部数据库同步数据吗？这将从远程服务器拉取最新记录。')) return;

            icon.classList.add('fa-spin');
            btn.disabled = true;

            try {
                const res = await fetch('/api/external-sync', { method: 'POST' }).then(r => r.json());
                if (res.code === 200) {
                    await fetchData();
                    updateTableAndPagination();
                    renderSummary();
                    updateMainChart();
                    updateRadarChart();
                    alert('外部同步成功！数据已更新。');
                } else {
                    alert('同步失败：' + res.msg);
                }
            } catch (err) {
                alert('网络错误：' + err.message);
            } finally {
                icon.classList.remove('fa-spin');
                btn.disabled = false;
            }
        });

        // Sync Data
        document.getElementById('sync-btn').addEventListener('click', async () => {
            if (!confirm('确定要从 CSV 文件同步最新数据吗？这将覆盖本地数据库中日期相同的旧记录。')) return;

            const btn = document.getElementById('sync-btn');
            const icon = btn.querySelector('i');
            icon.classList.add('fa-spin');
            btn.disabled = true;

            try {
                const res = await fetch('/api/sync', { method: 'POST' }).then(r => r.json());
                if (res.code === 200) {
                    await fetchData();
                    updateTableAndPagination();
                    renderSummary();
                    updateMainChart();
                    updateRadarChart();
                    alert('同步成功！');
                }
            } catch (err) {
                alert('同步失败：' + err.message);
            } finally {
                icon.classList.remove('fa-spin');
                btn.disabled = false;
            }
        });

        // Upload CSV
        document.getElementById('upload-btn').addEventListener('click', () => {
            document.getElementById('csv-upload').click();
        });

        document.getElementById('csv-upload').addEventListener('change', async (e) => {
            const file = e.target.files[0];
            if (!file) return;

            const formData = new FormData();
            formData.append('file', file);

            const btn = document.getElementById('upload-btn');
            btn.disabled = true;
            btn.textContent = '导入中...';

            try {
                const res = await fetch('/api/upload', {
                    method: 'POST',
                    body: formData
                }).then(r => r.json());

                if (res.code === 200) {
                    await fetchData();
                    updateTableAndPagination();
                    renderSummary();
                    updateMainChart();
                    updateRadarChart();
                    alert('导入成功！');
                } else {
                    alert('导入失败：' + res.msg);
                }
            } catch (err) {
                alert('导入出错：' + err.message);
            } finally {
                btn.disabled = false;
                btn.innerHTML = '<i class="fas fa-upload"></i><span>导入 CSV</span>';
                e.target.value = ''; // clear input
            }
        });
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