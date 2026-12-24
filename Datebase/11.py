import requests
import csv
import os
import pandas as pd
import matplotlib.pyplot as plt
import seaborn as sns
from datetime import datetime
import concurrent.futures

# ==================== 填入区：请将截取到的信息替换到这里 ====================
BASE_URL = "请填入网站主域名"
TARGET_URL = "请填入抓取数据的 API 地址"

# 从浏览器复制的完整 Headers
HEADERS = {
    "User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36",
    "Accept": "application/json, text/plain, */*",
    "Cookie": "请在这里粘贴完整的 Cookie",
    "Referer": BASE_URL
}

OUTPUT_DIR = "./output_new"
os.makedirs(OUTPUT_DIR, exist_ok=True)

# 设置中文字体
plt.rcParams['font.sans-serif'] = ['SimHei']
plt.rcParams['axes.unicode_minus'] = False
# =========================================================================

def fetch_data(video_id):
    """
    抓取单个视频的逻辑
    """
    try:
        # 这里需要根据实际的 URL 格式和参数进行调整
        # params = {"id": video_id}
        resp = requests.get(TARGET_URL, headers=HEADERS, timeout=10)
        resp.raise_for_status()
        data = resp.json()
        
        # TODO: 根据 Response 的预览图编写解析逻辑
        item = data.get("data", {})
        return {
            "视频ID": video_id,
            "标题": item.get("title", "未知"),
            "播放量": item.get("hot_count", 0),
            "抓取时间": datetime.now().strftime("%Y-%m-%d %H:%M:%S")
        }
    except Exception as e:
        print(f"❌ 视频 {video_id} 抓取失败: {e}")
        return None

def main():
    # 这里填入您想爬取的视频 ID 列表
    video_ids = ["1001", "1002"] 
    
    results = []
    print(f"🚀 开始并发爬取，目标数量: {len(video_ids)}")
    
    with concurrent.futures.ThreadPoolExecutor(max_workers=5) as executor:
        futures = [executor.submit(fetch_data, vid) for vid in video_ids]
        for future in concurrent.futures.as_completed(futures):
            res = future.result()
            if res:
                results.append(res)
                print(f"✅ 已完成: {len(results)}/{len(video_ids)}")

    if results:
        # 汇总保存
        df = pd.DataFrame(results)
        save_path = os.path.join(OUTPUT_DIR, "crawled_data.csv")
        df.to_csv(save_path, index=False, encoding="utf-8-sig")
        print(f"\n📊 数据已汇总保存至: {save_path}")
        
        # 简单分析看板
        try:
            plt.figure(figsize=(10, 6))
            sns.barplot(x="播放量", y="标题", data=df.sort_values("播放量", ascending=False).head(10))
            plt.title("爬取视频热度分析")
            plt.tight_layout()
            plt.savefig(os.path.join(OUTPUT_DIR, "quick_analysis.png"))
            print(f"🎨 可视化图表已生成")
        except Exception as e:
            print(f"⚠️ 绘图失败: {e}")

if __name__ == "__main__":
    main()
