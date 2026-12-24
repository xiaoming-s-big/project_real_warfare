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
    """从 API 获取所有标签 slug 和 name 的映射"""
    try:
        print(f"🔍 正在从 {API_TAGS} 获取全站标签分类...")
        resp = session.get(API_TAGS, headers=API_HEADERS, timeout=15)
        resp.raise_for_status()
        data = resp.json().get("data", {})
        categories = data.get("categories", [])
        
        tag_map = {} # slug -> name
        for cat in categories:
            tags = cat.get("tags", [])
            for t in tags:
                slug = t.get("slug")
                name = t.get("name")
                if slug and name:
                    tag_map[slug] = name
        
        print(f"✅ 成功获取 {len(tag_map)} 个标签分类。")
        return tag_map
    except Exception as e:
        print(f"❌ 获取标签失败: {e}")
        return {}

def fetch_video_ids_by_tag(tag_slug):
    """通过 HTML 抓取特定标签下的所有视频 ID"""
    video_ids = set()
    base_tag_url = f"{BASE_URL}/tag/{tag_slug}/"
    
    try:
        resp = session.get(base_tag_url, headers=COMMON_HEADERS, timeout=15)
        if resp.status_code != 200:
            return tag_slug, []
            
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
            
        # 3. 如果有分页，抓取后续页面
        if total_count > 20:
            total_pages = (total_count + 19) // 20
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
        
    return tag_slug, list(video_ids)

def get_video_detail_and_comments(video_id, tags_str):
    """抓取单视频的详情和评论统计，并记录最新评论时间及所有评论详情"""
    now = datetime.now()
    result = {
        "视频ID": video_id,
        "剧名": "未知",
        "标签": tags_str,
        "评分": 0,
        "总播放量": 0,
        "总评论数": 0,
        "上线时间": "",
        "集数": 0,
        "最新评论时间": "",
        "24h新增评论": 0,
        "3天内新增评论": 0,
        "7天内新增评论": 0,
        "状态": "失败"
    }
    all_comments_data = []
    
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
        
        # 2. 获取评论
        comment_url = f"{API_VIDEOS}/{video_id}/comments?page=1&size=100"
        c_resp = session.get(comment_url, headers=API_HEADERS, timeout=15)
        c_resp.raise_for_status()
        c_json = c_resp.json()
        if c_json.get("status") == 1:
            comments = c_json.get("data", {}).get("items", [])
            c24, c3, c7 = 0, 0, 0
            times = []
            for c in comments:
                c_time_str = c.get("created_at")
                if not c_time_str: continue
                
                # 收集所有评论详情
                all_comments_data.append({
                    "视频ID": video_id,
                    "剧名": result["剧名"],
                    "评论人": c.get("nickname"),
                    "内容": c.get("content"),
                    "评论时间": c_time_str,
                    "地区": c.get("ip_region")
                })

                try:
                    c_time = datetime.strptime(c_time_str, "%Y-%m-%d %H:%M:%S")
                    times.append(c_time)
                    diff = now - c_time
                    if diff <= timedelta(days=1): c24 += 1
                    if diff <= timedelta(days=3): c3 += 1
                    if diff <= timedelta(days=7): c7 += 1
                except:
                    continue
            
            if times:
                latest_time = max(times)
                result["最新评论时间"] = latest_time.strftime("%Y-%m-%d %H:%M:%S")

            result.update({
                "24h新增评论": c24,
                "3天内新增评论": c3,
                "7天内新增评论": c7
            })
            
    except Exception as e:
        pass
        
    return result, all_comments_data

def main():
    print("🚀 启动【黄果全站】深度评论热度监控 (33.py)...")
    start_time = time.time()
    
    tag_map = get_all_tags()
    if not tag_map:
        print("❌ 无法获取标签，任务终止。")
        return
    
    slugs = list(tag_map.keys())

    print(f"📂 正在从 {len(slugs)} 个标签分类中提取视频列表并建立关联...")
    vid_to_tags = {}
    with ThreadPoolExecutor(max_workers=20) as executor:
        futures = {executor.submit(fetch_video_ids_by_tag, slug): slug for slug in slugs}
        for future in as_completed(futures):
            slug, vids = future.result()
            tag_name = tag_map.get(slug, slug)
            for vid in vids:
                if vid not in vid_to_tags:
                    vid_to_tags[vid] = set()
                vid_to_tags[vid].add(tag_name)
    
    print(f"✅ 列表提取完成，去重后共发现 {len(vid_to_tags)} 个唯一视频。")
    
    print(f"📊 正在以 30 线程并发分析实时热度、最新评论及详情...")
    final_summary_data = []
    final_comments_data = []
    video_items = list(vid_to_tags.items())
    
    with ThreadPoolExecutor(max_workers=30) as executor:
        futures = [executor.submit(get_video_detail_and_comments, vid, ", ".join(sorted(list(tags)))) 
                   for vid, tags in video_items]
        for i, future in enumerate(as_completed(futures)):
            summary, comments = future.result()
            if summary["状态"] == "成功":
                final_summary_data.append(summary)
                final_comments_data.extend(comments)
            if (i + 1) % 100 == 0:
                print(f"  进度: 已分析 {i + 1}/{len(video_items)} 部剧集")

    if not final_summary_data:
        print("❌ 未抓取到有效数据。")
        return

    # --- 处理汇总表 ---
    df_summary = pd.DataFrame(final_summary_data)
    print("⏳ 正在根据最新评论时间进行全局排序...")
    df_summary['最新评论时间_dt'] = pd.to_datetime(df_summary['最新评论时间'], errors='coerce')
    df_summary = df_summary.sort_values(by='最新评论时间_dt', ascending=False)
    df_summary_save = df_summary.drop(columns=['最新评论时间_dt'])

    timestamp = datetime.now().strftime("%Y%m%d_%H%M")
    summary_path = os.path.join(OUTPUT_DIR, f"full_site_master_data_{timestamp}.csv")
    df_summary_save.to_csv(summary_path, index=False, encoding="utf-8-sig")
    print(f"\n💾 汇总数据已保存 (含标签及最新评论时间): {summary_path}")

    # --- 处理评论详表 ---
    if final_comments_data:
        df_comments = pd.DataFrame(final_comments_data)
        # 按评论时间排序
        df_comments['评论时间_dt'] = pd.to_datetime(df_comments['评论时间'], errors='coerce')
        df_comments = df_comments.sort_values(by='评论时间_dt', ascending=False)
        df_comments = df_comments.drop(columns=['评论时间_dt'])
        
        comments_path = os.path.join(OUTPUT_DIR, f"full_site_comments_detailed_{timestamp}.csv")
        df_comments.to_csv(comments_path, index=False, encoding="utf-8-sig")
        print(f"💾 所有评论详细时间表已保存 (已按时间排序): {comments_path}")

    # --- 可视化看板 ---
    chart_configs = [
        ("24h新增评论", "full_site_24h新增评论.png", "今日 (24h) 最火爆款"),
        ("3天内新增评论", "full_site_3天内新增评论.png", "近 3 天热度最高"),
        ("7天内新增评论", "full_site_7天内新增评论.png", "本周 (7天) 互动最强")
    ]
    
    for col, filename, title_label in chart_configs:
        top_df = df_summary[df_summary[col] > 0].sort_values(by=col, ascending=False).head(15)
        
        if top_df.empty:
            print(f"⚠️ {title_label} 暂无新增数据，跳过图表。")
            continue
            
        plt.figure(figsize=(16, 12))
        top_df = top_df.reset_index(drop=True)
        top_df['展示名'] = top_df.apply(lambda x: f"TOP{top_df.index.get_loc(x.name)+1} {x['剧名']}", axis=1)
        
        color_palette = "Reds_r" if "24h" in filename else ("Oranges_r" if "3天" in filename else "YlOrBr_r")
        bar = sns.barplot(x=col, y="展示名", data=top_df, palette=color_palette)
        
        for p in bar.patches:
            width = p.get_width()
            # 移除图标以防止某些环境下字体渲染问题，改为文字
            bar.text(width + 0.2, p.get_y() + p.get_height()/2, 
                     f"+{int(width)} 评论", ha='left', va='center', 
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
