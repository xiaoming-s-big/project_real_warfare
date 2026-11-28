document.addEventListener('DOMContentLoaded', () => {
    // State Management
    let state = {
        allDramas: [],
        filteredDramas: [],
        summary: {},
        trendData: [], // 存储趋势数据
        selectedDrama: null,
        sortConfig: { key: 'plays', direction: 'desc' },
        charts: {},
        pageSize: 20,
        currentPage: 1
    };

    // Initialize UI
    init();

    async function init() {
        updateDate();
        await fetchData();
        initCharts();
        renderTable();
        renderPagination();
        renderSummary();
        setupEventListeners();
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
            // 获取剧集列表、全站概览、以及全站趋势
            const [statsRes, summaryRes, trendRes] = await Promise.all([
                fetch('/api/dramas').then(r => r.json()),
                fetch('/api/summary').then(r => r.json()),
                fetch('/api/trend').then(r => r.json())
            ]);
            
            if (statsRes.code === 200) {
                state.allDramas = statsRes.data;
                state.filteredDramas = [...state.allDramas];
            }
            
            if (summaryRes.code === 200) {
                state.summary = summaryRes.data;
            }

            if (trendRes.code === 200) {
                state.trendData = trendRes.data;
            }
            
            sortDramas('plays', 'desc');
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
                textStyle: { color: '#f8fafc' }
            },
            legend: {
                textStyle: { color: '#94a3b8' },
                bottom: 0
            },
            grid: { top: '10%', left: '3%', right: '3%', bottom: '15%', containLabel: true },
            xAxis: {
                type: 'category',
                data: data.dates,
                axisLine: { lineStyle: { color: '#334155' } },
                axisLabel: { color: '#64748b' }
            },
            yAxis: [
                {
                    type: 'value',
                    name: '播放量 / UV',
                    splitLine: { lineStyle: { color: '#1e293b' } },
                    axisLabel: { color: '#64748b' }
                },
                {
                    type: 'value',
                    name: '百分比',
                    min: 0,
                    max: 100,
                    axisLabel: { formatter: '{value}%', color: '#64748b' },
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
                    itemStyle: { color: '#10b981' }
                },
                {
                    name: '完播率',
                    type: 'line',
                    yAxisIndex: 1,
                    smooth: true,
                    data: data.completion,
                    itemStyle: { color: '#f59e0b' }
                }
            ]
        };
        state.charts.main.setOption(option);
    }

    function formatTrendData(rawTrend) {
        if (!rawTrend || rawTrend.length === 0) {
            return { dates: [], plays: [], uv: [], completion: [] };
        }
        return {
            dates: rawTrend.map(d => new Date(d.stat_date).toLocaleDateString('zh-CN', { month: 'numeric', day: 'numeric' })),
            plays: rawTrend.map(d => d.plays),
            uv: rawTrend.map(d => d.uv),
            completion: rawTrend.map(d => d.completion_rate.toFixed(1))
        };
    }

    function updateRadarChart() {
        const drama = state.selectedDrama || {
            completion_rate: state.summary.avg_completion || 0,
            d1_retention: state.summary.avg_d1 || 0,
            conv_rate: 5,
            bounce_rate: 35,
            avg_watch_time: 80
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
                splitArea: { show: false },
                axisLine: { lineStyle: { color: '#334155' } },
                splitLine: { lineStyle: { color: '#334155' } }
            },
            series: [{
                type: 'radar',
                data: [{
                    value: [
                        drama.completion_rate,
                        drama.d1_retention,
                        drama.conv_rate || 5,
                        100 - (drama.bounce_rate || 35),
                        drama.avg_watch_time || 80
                    ],
                    name: '表现评分',
                    areaStyle: { color: 'rgba(59, 130, 246, 0.2)' },
                    lineStyle: { color: '#3b82f6', width: 2 },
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
        const plays = data.length ? data.map(d => d.plays) : [0];
        const uv = data.length ? data.map(d => d.uv) : [0];
        const completion = data.length ? data.map(d => d.completion_rate) : [0];
        
        // 留存率如果没有历史，则用随机或者最后一个点
        const retention = data.length ? data.map(d => (state.selectedDrama ? state.selectedDrama.d1_retention : state.summary.avg_d1) * (0.9 + Math.random() * 0.2)) : [0];

        state.charts.sparkPlays.setOption(sparkOption('#3b82f6', plays));
        state.charts.sparkUV.setOption(sparkOption('#10b981', uv));
        state.charts.sparkCompletion.setOption(sparkOption('#f59e0b', completion));
        state.charts.sparkRetention.setOption(sparkOption('#f43f5e', retention));
    }

    function renderSummary() {
        const data = state.selectedDrama || state.summary;
        
        animateValue('total-plays', state.selectedDrama ? data.plays : (data.total_plays || 0));
        animateValue('total-uv', state.selectedDrama ? data.uv : (data.total_uv || 0));
        
        const completion = state.selectedDrama ? data.completion_rate : (data.avg_completion || 0);
        const retention = state.selectedDrama ? data.d1_retention : (data.avg_d1 || 0);
        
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
            tbody.innerHTML = '<tr><td colspan="7" class="px-6 py-10 text-center text-slate-500 italic">暂无数据</td></tr>';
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
            <tr class="group transition-colors ${state.selectedDrama?.id === drama.id ? 'bg-blue-500/10 border-l-4 border-blue-500' : ''}" data-id="${drama.id}">
                <td class="px-6 py-4 text-xs font-mono text-slate-500">${drama.drama_id}</td>
                <td class="px-6 py-4 cursor-pointer drama-name-cell" data-id="${drama.id}">
                    <div class="text-sm font-medium text-white group-hover:text-blue-400 transition-colors">${drama.name || '未命名'}</div>
                </td>
                <td class="px-6 py-4 text-right text-sm text-slate-300">${(drama.plays || 0).toLocaleString()}</td>
                <td class="px-6 py-4 text-right text-sm text-slate-300">${(drama.uv || 0).toLocaleString()}</td>
                <td class="px-6 py-4 text-right">
                    <div class="flex items-center justify-end gap-2">
                        <div class="w-12 bg-slate-700 h-1 rounded-full overflow-hidden">
                            <div class="bg-amber-500 h-full" style="width: ${drama.completion_rate || 0}%"></div>
                        </div>
                        <span class="text-xs text-slate-400 w-10">${(drama.completion_rate || 0).toFixed(1)}%</span>
                    </div>
                </td>
                <td class="px-6 py-4 text-right text-sm text-slate-300">${(drama.d1_retention || 0).toFixed(1)}%</td>
                <td class="px-6 py-4 text-right text-sm text-slate-300">${(drama.conv_rate || 0).toFixed(1)}%</td>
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
    }

    async function handleDrillDown(id) {
        const drama = state.allDramas.find(d => d.id === id || d.drama_id === id);
        
        if (state.selectedDrama?.id === id) {
            // 取消选中，返回全局数据
            state.selectedDrama = null;
            document.getElementById('current-drama-info').classList.add('hidden');
            await fetchData(); // 重新获取全局趋势
        } else {
            // 选中单剧
            state.selectedDrama = drama;
            document.getElementById('current-drama-info').classList.remove('hidden');
            document.getElementById('selected-drama-name').textContent = drama.drama_name || drama.name;
            
            // 获取单剧趋势数据
            try {
                const res = await fetch(`/api/trend?drama_id=${id}`).then(r => r.json());
                if (res.code === 200) {
                    state.trendData = res.data;
                }
            } catch (err) {
                console.error('获取剧集趋势失败:', err);
            }
        }
        
        updateTableAndPagination();
        renderSummary();
        updateMainChart();
        updateRadarChart();
        updateSparklines();
        
        window.scrollTo({ top: 0, behavior: 'smooth' });
    }

    function setupEventListeners() {
        // Page Size Selection
        document.getElementById('page-size-select').addEventListener('change', (e) => {
            state.pageSize = parseInt(e.target.value);
            state.currentPage = 1;
            updateTableAndPagination();
        });

        document.getElementById('drama-search').addEventListener('input', (e) => {
            const term = e.target.value.toLowerCase();
            state.filteredDramas = state.allDramas.filter(d => 
                (d.drama_name || d.name || '').toLowerCase().includes(term) || (d.drama_id || d.id).includes(term)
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
            await fetchData(); // 重新获取全局趋势
            updateTableAndPagination();
            renderSummary();
            updateMainChart();
            updateRadarChart();
            updateSparklines();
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

        // Sync Data
        document.getElementById('sync-btn').addEventListener('click', async () => {
            const btn = document.getElementById('sync-btn');
            const icon = btn.querySelector('i');
            icon.classList.add('fa-spin');
            btn.disabled = true;

            try {
                const res = await fetch('/api/sync', { method: 'POST' }).then(r => r.json());
                if (res.code === 200) {
                    await fetchData();
                    renderTable();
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
                    renderTable();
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
            let v1 = a[key] || 0;
            let v2 = b[key] || 0;
            if (typeof v1 === 'string') {
                v1 = v1.toLowerCase();
                v2 = v2.toLowerCase();
            }
            if (v1 < v2) return direction === 'asc' ? -1 : 1;
            if (v1 > v2) return direction === 'asc' ? 1 : -1;
            return 0;
        });
    }
});
