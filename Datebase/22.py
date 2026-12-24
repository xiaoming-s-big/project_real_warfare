import requests
import pandas as pd
import os
from datetime import datetime
import matplotlib.pyplot as plt
import seaborn as sns

# ==================== 配置区 ====================
CONFIG = {
    "base_url": "https://huangguoai.com",
    "rank_api": "https://huangguoai.com/api/ranks/{category}?page=1&size=20",
    "categories": {
        "hot": "热播榜",
        "recommend": "推荐榜",
        "potential": "飙升榜"
    },
    "headers": {
        "User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36",
        "Accept": "application/json, text/plain, */*",
        "Referer": "https://huangguoai.com/ranks/hot/"
    }
}

OUTPUT_DIR = "./rank_results"
os.makedirs(OUTPUT_DIR, exist_ok=True)

# 设置绘图中文字体
plt.rcParams['font.sans-serif'] = ['SimHei']
plt.rcParams['axes.unicode_minus'] = False

def fetch_rank_data(category_slug, category_name):
    """抓取指定榜单的 Top 20 数据"""
    try:
        url = CONFIG["rank_api"].format(category=category_slug)
        print(f"正在抓取 {category_name}...")
        resp = requests.get(url, headers=CONFIG["headers"], timeout=15)
        resp.raise_for_status()
        items = resp.json().get("data", {}).get("items", [])
        
        parsed_items = []
        for item in items:
            metrics = item.get("metrics", {})
            parsed_items.append({
                "榜单类型": category_name,
                "当前排名": item.get("rank"),
                "剧名": item.get("title"),
                "评分": item.get("score"),
                "播放量": metrics.get("play", 0),
                "点赞数": metrics.get("like", 0),
                "收藏数": metrics.get("collect", 0),
                "评论数": metrics.get("comment", 0),
                "热力指数": item.get("metric_value"),
                "标签": " / ".join(item.get("tags", [])),
                "集数": item.get("episode_count"),
                "视频ID": item.get("video_id")
            })
        return parsed_items
    except Exception as e:
        print(f"❌ {category_name} 抓取失败: {e}")
        return []

def main():
    all_data = []
    
    # 1. 依次抓取三个榜单
    for slug, name in CONFIG["categories"].items():
        data = fetch_rank_data(slug, name)
        all_data.extend(data)

    if all_data:
        # 2. 汇总保存为 CSV
        df = pd.DataFrame(all_data)
        today = datetime.now().strftime('%m%d')
        csv_path = os.path.join(OUTPUT_DIR, f"triple_ranks_{today}.csv")
        df.to_csv(csv_path, index=False, encoding="utf-8-sig")
        print(f"\n✅ 三大榜单数据已汇总保存: {csv_path}")

        # 3. 极简直观柱状图 (排名+剧名+评论数+集数)
        try:
            print("\n📊 正在生成极简直观柱状图...")
            # 仅取 Top 5
            df_plot = df.groupby("榜单类型").head(5).copy()
            
            # 构造新的剧名：包含排名，例如 "TOP1-剧名"
            df_plot['展示剧名'] = df_plot.apply(lambda x: f"TOP{x['当前排名']} {x['剧名']}", axis=1)

            # 设置绘图风格
            sns.set_theme(style="whitegrid", font='SimHei', rc={'axes.unicode_minus': False})
            plt.figure(figsize=(16, 10))
            
            # 绘制横向柱状图，展示评论数
            bar_plot = sns.barplot(x="评论数", y="展示剧名", hue="榜单类型", data=df_plot, palette="Set2")
            
            # 在柱体旁边标注具体数据：评论数 和 集数
            for i, p in enumerate(bar_plot.patches):
                width = p.get_width()
                if width > 0:
                    # 找到对应的数据行
                    row_idx = i % len(df_plot)
                    row = df_plot.iloc[row_idx]
                    label = f"💬{int(width)} | 📺{int(row['集数'])}集 | ⭐{row['评分']}分"
                    bar_plot.text(width + 5, p.get_y() + p.get_height()/2, 
                                 label, ha='left', va='center', fontsize=11, fontweight='bold')

            plt.title(f"黄果短剧三大榜单核心数据对比 ({datetime.now().strftime('%Y-%m-%d')})", 
                      fontsize=20, fontweight='bold', pad=20)
            plt.xlabel("评论互动数量", fontsize=14)
            plt.ylabel("", fontsize=14)
            plt.legend(title="榜单类型", loc='lower right')
            plt.tight_layout()
            
            img_path = os.path.join(OUTPUT_DIR, "triple_ranks_dashboard.png")
            plt.savefig(img_path, dpi=120)
            plt.close()
            print(f"✅ 直观柱状图已生成: {img_path}")
        except Exception as e:
            print(f"⚠️ 绘图失败: {e}")
            import traceback
            traceback.print_exc()

        # 4. 终端格式化打印 (直接在控制台看数据)
        print("\n" + "核心数据预览 (各榜单 Top 5)".center(80, "="))
        for name in CONFIG["categories"].values():
            print(f"\n🔥 {name} 头部数据：")
            subset = df[df["榜单类型"] == name].head(5)
            # 打印表头
            header = f"{'排名':<4} {'剧名':<20} {'评分':<5} {'播放量':<12} {'评论':<6} {'集数':<4} {'热度':<6}"
            print("-" * 80)
            print(header)
            print("-" * 80)
            for _, row in subset.iterrows():
                # 截断过长的剧名
                title = row['剧名'][:18] + '..' if len(row['剧名']) > 18 else row['剧名']
                print(f"{row['当前排名']:<4} {title:<20} {row['评分']:<5} {row['播放量']:<12} {row['评论数']:<6} {row['集数']:<4} {row['热力指数']:<6}")
        print("\n" + "="*80)

if __name__ == "__main__":
    main()
