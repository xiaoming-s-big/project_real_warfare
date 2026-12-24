import requests
import pandas as pd
import os
import matplotlib.pyplot as plt
import seaborn as sns
from datetime import datetime, timedelta
from concurrent.futures import ThreadPoolExecutor, as_completed
import time
import re
from bs4 import BeautifulSoup
import json

# ==================== 配置区 ====================
BASE_URL = "https://huangguoai.com"
API_VIDEOS = f"{BASE_URL}/api/videos"
API_TAGS = f"{BASE_URL}/api/tags"
OUTPUT_DIR = "./full_site_realtime_results"
os.makedirs(OUTPUT_DIR, exist_ok=True)

# 优化: 配置更强的连接池
session = requests.Session()
adapter = requests.adapters.HTTPAdapter(pool_connections=100, pool_maxsize=100, max_retries=3)
session.mount('https://', adapter)
session.mount('http://', adapter)

# 设置绘图风格
plt.rcParams['font.sans-serif'] = ['SimHei']
plt.rcParams['axes.unicode_minus'] = False
sns.set_theme(style="whitegrid", font='SimHei')

COMMON_HEADERS = {
    "User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36",
    "Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7",
    "Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
    "Referer": f"{BASE_URL}/",
    "Origin": BASE_URL,
    "Connection": "keep-alive",
}

API_HEADERS = COMMON_HEADERS.copy()
API_HEADERS["Accept"] = "application/json, text/plain, */*"

def get_all_tags():
    """从 API 获取所有标签 slug"""
    try:
        print(f"🔍 正在从 {API_TAGS} 获取全站标签分类...")
        resp = session.get(API_TAGS, headers=API_HEADERS, timeout=15)
        resp.raise_for_status()
        data = resp.json().get("data", {})
        categories = data.get("categories", [])
        
        all_slugs = []
        for cat in categories:
            tags = cat.get("tags", [])
            for t in tags:
                slug = t.get("slug")
                if slug:
                    all_slugs.append(slug)
        
        all_slugs = list(set(all_slugs))
        print(f"✅ 成功获取 {len(all_slugs)} 个标签分类。")
        return all_slugs
    except Exception as e:
        print(f"❌ 获取标签失败: {e}")
        return []

def fetch_video_ids_by_tag(tag_slug):
    """通过 HTML 抓取特定标签下的所有视频 ID"""
    video_ids = set()
    base_tag_url = f"{BASE_URL}/tag/{tag_slug}/"
    
    try:
        resp = session.get(base_tag_url, headers=COMMON_HEADERS, timeout=15)
        if resp.status_code != 200:
            return []
            
        soup = BeautifulSoup(resp.text, 'lxml')
        
        # 1. 获取总数以确定分页
        total_count = 0
        h2_tags = soup.find_all('h2')
        for h2 in h2_tags:
            text = h2.get_text()
            if '共' in text and '部' in text:
                match = re.search(r'共\s*(\d+)\s*部', text)
                if match:
                    total_count = int(match.group(1))
                    break
        
        # 2. 抓取当前页面链接
        def extract_vids(s):
            links = s.find_all('a', href=re.compile(r'^/video/\d+/?$'))
            for a in links:
                vid_match = re.search(r'/video/(\d+)/?', a['href'])
                if vid_match:
                    video_ids.add(vid_match.group(1))

        extract_vids(soup)
            
        # 3. 如果有分页，抓取后续页面 (每页通常 20 个)
        if total_count > 20:
            total_pages = (total_count + 19) // 20
            # 限制一下，防止过多请求，这里取前 5 页通常足够覆盖大部分热门或新剧
            # 如果要全量，可以去掉 min(total_pages, 20)
            max_p = min(total_pages, 50) 
            for page in range(2, max_p + 1):
                page_url = f"{base_tag_url}page/{page}/"
                try:
                    p_resp = session.get(page_url, headers=COMMON_HEADERS, timeout=15)
                    if p_resp.status_code == 200:
                        p_soup = BeautifulSoup(p_resp.text, 'lxml')
                        extract_vids(p_soup)
                    else:
                        break
                except:
                    break
    except Exception as e:
        pass
        
    return list(video_ids)

def get_video_detail_and_comments(video_id):
    """抓取单视频的详情和评论统计"""
    now = datetime.now()
    result = {
        "视频ID": video_id,
        "剧名": "未知",
        "评分": 0,
        "总播放量": 0,
        "总评论数": 0,
        "上线时间": "",
        "集数": 0,
        "24h新增评论": 0,
        "3天内新增评论": 0,
        "7天内新增评论": 0,
        "状态": "失败"
    }
    
    try:
        # 1. 获取详情
        detail_url = f"{API_VIDEOS}/{video_id}"
        d_resp = session.get(detail_url, headers=API_HEADERS, timeout=15)
        d_resp.raise_for_status()
        d_json = d_resp.json()
        if d_json.get("status") == 1:
            info = d_json.get("data", {})
            counts = info.get("counts", {})
            result.update({
                "剧名": info.get("title"),
                "评分": info.get("score"),
                "总播放量": counts.get("hot", 0),
                "总评论数": counts.get("comment", 0),
                "上线时间": info.get("created_at"),
                "集数": info.get("episode_count", 0),
                "状态": "成功"
            })
        
        # 2. 获取评论并统计时间窗
        comment_url = f"{API_VIDEOS}/{video_id}/comments?page=1&size=100"
        c_resp = session.get(comment_url, headers=API_HEADERS, timeout=15)
        c_resp.raise_for_status()
        c_json = c_resp.json()
        if c_json.get("status") == 1:
            comments = c_json.get("data", {}).get("items", [])
            c24, c3, c7 = 0, 0, 0
            for c in comments:
                c_time_str = c.get("created_at")
                if not c_time_str: continue
                try:
                    c_time = datetime.strptime(c_time_str, "%Y-%m-%d %H:%M:%S")
                    diff = now - c_time
                    if diff <= timedelta(days=1): c24 += 1
                    if diff <= timedelta(days=3): c3 += 1
                    if diff <= timedelta(days=7): c7 += 1
                except:
                    continue
            result.update({
                "24h新增评论": c24,
                "3天内新增评论": c3,
                "7天内新增评论": c7
            })
            
    except Exception as e:
        pass
        
    return result

def main():
    print("🚀 启动【黄果全站】深度评论热度监控 (33.py)...")
    start_time = time.time()
    
    # 1. 获取所有标签
    slugs = get_all_tags()
    if not slugs:
        print("❌ 无法获取标签，任务终止。")
        return

    # 2. 并发抓取各标签下的视频 ID
    print(f"📂 正在从 {len(slugs)} 个标签分类中提取视频列表...")
    all_video_ids = set()
    with ThreadPoolExecutor(max_workers=20) as executor:
        futures = {executor.submit(fetch_video_ids_by_tag, slug): slug for slug in slugs}
        for future in as_completed(futures):
            vids = future.result()
            if vids:
                all_video_ids.update(vids)
    
    print(f"✅ 列表提取完成，去重后共发现 {len(all_video_ids)} 个唯一视频。")
    
    # 3. 并发抓取详情和评论分析
    print(f"📊 正在以 30 线程并发分析实时热度 (预计耗时取决于视频总量)...")
    final_data = []
    video_list = list(all_video_ids)
    
    with ThreadPoolExecutor(max_workers=30) as executor:
        futures = [executor.submit(get_video_detail_and_comments, vid) for vid in video_list]
        for i, future in enumerate(as_completed(futures)):
            res = future.result()
            if res["状态"] == "成功":
                final_data.append(res)
            if (i + 1) % 100 == 0:
                print(f"  进度: 已分析 {i + 1}/{len(video_list)} 部剧集")

    if not final_data:
        print("❌ 未抓取到有效数据。")
        return

    df = pd.DataFrame(final_data)

    # 4. 持久化存储
    timestamp = datetime.now().strftime("%Y%m%d_%H%M")
    csv_path = os.path.join(OUTPUT_DIR, f"full_site_master_data_{timestamp}.csv")
    df.to_csv(csv_path, index=False, encoding="utf-8-sig")
    print(f"\n💾 全量数据已保存至: {csv_path}")

    # 5. 可视化看板
    print("🎨 正在生成热度排行榜图表...")
    chart_configs = [
        ("24h新增评论", "full_site_24h新增评论.png", "今日 (24h) 最火爆款"),
        ("3天内新增评论", "full_site_3天内新增评论.png", "近 3 天热度最高"),
        ("7天内新增评论", "full_site_7天内新增评论.png", "本周 (7天) 互动最强")
    ]
    
    for col, filename, title_label in chart_configs:
        # 过滤掉 0 评论的，按新增评论数排序
        top_df = df[df[col] > 0].sort_values(by=col, ascending=False).head(15)
        
        if top_df.empty:
            print(f"⚠️ {title_label} 暂无新增数据，跳过图表。")
            continue
            
        plt.figure(figsize=(16, 12))
        top_df = top_df.reset_index(drop=True)
        # 构造展示名：TOP1 剧名
        top_df['展示名'] = top_df.apply(lambda x: f"TOP{top_df.index.get_loc(x.name)+1} {x['剧名']}", axis=1)
        
        color_palette = "Reds_r" if "24h" in filename else ("Oranges_r" if "3天" in filename else "YlOrBr_r")
        bar = sns.barplot(x=col, y="展示名", data=top_df, palette=color_palette)
        
        # 添加数值标注
        for p in bar.patches:
            width = p.get_width()
            bar.text(width + 0.2, p.get_y() + p.get_height()/2, 
                     f"🔥 +{int(width)} 评论", ha='left', va='center', 
                     fontsize=12, fontweight='bold', color='#c0392b')
            
        plt.title(f"黄果短剧：{title_label} (全站实时计数)", fontsize=24, fontweight='bold', pad=30)
        plt.xlabel("新增评论数量", fontsize=16)
        plt.ylabel("")
        plt.grid(axis='x', linestyle='--', alpha=0.7)
        plt.tight_layout()
        
        img_path = os.path.join(OUTPUT_DIR, filename)
        plt.savefig(img_path, dpi=120)
        plt.close()
        print(f"✅ 看板已生成: {img_path}")

    end_time = time.time()
    print(f"\n✨ 全站扫描任务圆满完成！总耗时: {int(end_time - start_time)}秒")
    print(f"📂 结果存放在: {os.path.abspath(OUTPUT_DIR)}")

if __name__ == "__main__":
    main()
