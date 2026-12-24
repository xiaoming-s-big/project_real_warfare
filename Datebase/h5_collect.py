"""H5 全站公开目录评论热度采集，按 33.py 标准交付两份 CSV 和三张 TOP10 图。
直接运行即可；依赖：python -m pip install requests pycryptodome matplotlib
新增评论按创建时间统计，历史明细不等于近期新增。公开目录覆盖和评论完整性单独报告。
"""
import argparse
import base64
import csv
import hashlib
import json
import logging
import os
import random
import sys
import threading
import time
from collections import Counter
from concurrent.futures import ThreadPoolExecutor, wait, FIRST_COMPLETED
from datetime import datetime, timedelta, timezone
from pathlib import Path
from urllib.parse import urlsplit

import requests
from Crypto.Cipher import AES
from Crypto.Util.Padding import pad, unpad

LOG = logging.getLogger("h5_collect")


ENTRY_URL = "https://p2.tdaqmiff.cc/"

KEY = b"MZWoFXxL7t5S0XdY"

IV = b"ZhsuMTpBuUdpcGkL"

TZ = timezone(timedelta(hours=8))

SUMMARY_FIELDS = ["视频ID", "剧名", "标签", "评分", "总播放量", "总评论数", "上线时间", "集数",
                  "最新评论时间", "24h新增评论", "3天内新增评论", "7天内新增评论", "状态"]
COMMENT_FIELDS = ["视频ID", "剧名", "评论人", "内容", "评论时间", "地区",
                  "评论ID", "点赞数", "回复数", "用户ID"]

class AccessRestricted(RuntimeError):
    """访问限制须停止整个任务，不轮换代理绕过。"""

def encode_request(payload, timestamp=None):
    timestamp = int(time.time()) if timestamp is None else timestamp
    raw = json.dumps(payload, ensure_ascii=False, separators=(",", ":")).encode()
    data = base64.b64encode(AES.new(KEY, AES.MODE_CBC, IV).encrypt(pad(raw, 16))).decode()
    source = f"_ver=v1&data={data}&timestamp={timestamp}{KEY.decode()}"
    sign = hashlib.md5(hashlib.sha256(source.encode()).hexdigest().encode()).hexdigest()
    return {"_ver": "v1", "data": data, "timestamp": timestamp, "sign": sign}

def decode_response(envelope):
    if isinstance(envelope.get("data"), str):
        raw = base64.b64decode(envelope["data"], validate=True)
        envelope = json.loads(unpad(AES.new(KEY, AES.MODE_CBC, IV).decrypt(raw), 16))
    code = envelope.get("code", envelope.get("status"))
    if code not in (200, 1):
        raise ValueError(f"H5 业务错误 {code}: {envelope.get('message', envelope.get('msg', '未知错误'))}")
    if "data" not in envelope:
        raise ValueError("H5 响应缺少 data")
    return envelope["data"]

class H5Client:
    def __init__(self, entry_url=ENTRY_URL, interval=1.0, timeout=20, proxy=None):
        parts = urlsplit(entry_url)
        if parts.scheme != "https" or not parts.netloc:
            raise ValueError("入口必须是有效 HTTPS URL")
        self.base = f"{parts.scheme}://{parts.netloc}/api/v1/content/"
        self.session = requests.Session()
        self.session.headers.update({
            "User-Agent": "Mozilla/5.0 (Linux; Android 12) AppleWebKit/537.36 Chrome/120.0 Mobile Safari/537.36",
            "Referer": entry_url, "Origin": f"{parts.scheme}://{parts.netloc}",
            "User-Version": "1.8.0",
            "Accept": "application/json, text/plain, */*",
            "Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
            "Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors",
            "Sec-Fetch-Site": "same-origin",
        })
        if proxy:
            self.session.proxies.update({"http": proxy, "https": proxy})
        if os.environ.get("H5_COOKIE"):
            self.session.headers["Cookie"] = os.environ["H5_COOKIE"]
        self.interval = interval
        self.timeout = timeout
        self.last_request = 0

    def post(self, path, payload):
        for attempt in range(3):
            time.sleep(max(0, self.interval + random.uniform(0, self.interval * 0.5) - (time.monotonic() - self.last_request)))
            self.last_request = time.monotonic()
            try:
                response = self.session.post(self.base + path, data=encode_request(payload), timeout=self.timeout)
                if response.status_code in (401, 403, 429):
                    if response.status_code != 429 or attempt == 2:
                        raise AccessRestricted(f"HTTP {response.status_code}，停止采集，请检查访问权限或稍后重试")
                if response.status_code == 429 or response.status_code >= 500:
                    if attempt < 2:
                        retry_after = response.headers.get("Retry-After", "")
                        time.sleep(min(120, max(2 ** (attempt + 1), int(retry_after) if retry_after.isdigit() else 0)))
                        continue
                response.raise_for_status()
                return decode_response(response.json())
            except (requests.Timeout, requests.ConnectionError):
                if attempt == 2:
                    raise
                time.sleep(2 ** (attempt + 1))
        raise RuntimeError("请求重试耗尽")

    def close(self):
        self.session.close()

def discover_videos(data):
    """仅识别含标题的内容卡片，避免把频道/分类 ID 当成视频 ID。"""
    videos = {}

    def walk(node):
        if isinstance(node, dict):
            if node.get("id") and node.get("title") and any(
                key in node for key in ("cover_url", "episode_count", "comment_count")
            ):
                videos[str(node["id"])] = node
                return
            for value in node.values():
                walk(value)
        elif isinstance(node, list):
            for value in node:
                walk(value)

    walk(data)
    return list(videos.values())

def parse_time(value):
    if value is None or value == "":
        return None
    try:
        text = str(value).strip()
        if text.replace(".", "", 1).isdigit():
            stamp = float(text)
            return datetime.fromtimestamp(stamp / 1000 if stamp > 1e11 else stamp, TZ)
        parsed = datetime.fromisoformat(text.replace("Z", "+00:00"))
        return parsed.replace(tzinfo=TZ) if parsed.tzinfo is None else parsed.astimezone(TZ)
    except (ValueError, OverflowError, OSError):
        return None

def number(value):
    try:
        return int(value)
    except (ValueError, TypeError):
        return None

def comment_key(item):
    if item.get("id") is not None:
        return str(item["id"])
    return hashlib.sha256(json.dumps(item, sort_keys=True, ensure_ascii=False).encode()).hexdigest()

def analyze_video(item, detail, comments, total, reason, error, now):
    video_id = item["id"]
    info = dict(item)
    info.update(detail)
    title = info.get("title", str(video_id))
    tags = info.get("tags") or []
    if not isinstance(tags, str):
        tags = ", ".join(str(t.get("name", "")) if isinstance(t, dict) else str(t) for t in tags)
    times, rows = [], []
    invalid = future = 0
    for comment in comments:
        date = parse_time(comment.get("created_at"))
        if date is None:
            invalid += 1
        elif date > now:
            future += 1
        else:
            times.append(date)
        user = comment.get("user") or {}
        if not isinstance(user, dict):
            user = {}
        rows.append({"视频ID": video_id, "剧名": title, "评论ID": comment.get("id", ""),
                     "评论人": comment.get("nickname") or user.get("nickname") or user.get("name", ""),
                     "内容": comment.get("comment", comment.get("content", "")),
                     "评论时间": date.strftime("%Y-%m-%d %H:%M:%S") if date else comment.get("created_at", ""),
                     "地区": comment.get("cityname") or comment.get("ipstr", ""),
                     "点赞数": comment.get("like_num", ""), "回复数": comment.get("reply_count", ""),
                     "用户ID": comment.get("uid", user.get("uid", ""))})
    reported = number(info.get("comment", info.get("comment_count")))
    summary = {"视频ID": video_id, "剧名": title, "标签": tags,
               "评分": info.get("score", ""),
               "总播放量": info.get("real_view", ""),
               "热度heat": info.get("heat", ""),
               "总评论数": reported, "评论列表接口总数": total,
                "上线时间": parse_time(info.get("created_at")).strftime("%Y-%m-%d %H:%M:%S") if parse_time(info.get("created_at")) else "", "集数": info.get("episode_count", ""),
               "最新评论时间": max(times).isoformat(sep=" ") if times else "",
               "24h新增评论": sum(now - date <= timedelta(days=1) for date in times),
               "3天内新增评论": sum(now - date <= timedelta(days=3) for date in times),
               "7天内新增评论": sum(now - date <= timedelta(days=7) for date in times),
               "实际采集评论数": len(comments), "无效时间数": invalid, "未来时间数": future,
               "分页状态": reason, "状态": "部分失败" if error else "成功", "错误": error,
               "统计截止时间": now.isoformat(sep=" ")}
    summary["采集覆盖率"] = round(len(comments) / total, 4) if total else ""
    return summary, rows

def write_csv(path, rows, fields=None):
    fields = fields or (list(rows[0]) if rows else [])
    with path.open("w", encoding="utf-8-sig", newline="") as file:
        writer = csv.DictWriter(file, fieldnames=fields, extrasaction="ignore")
        writer.writeheader()
        for row in rows:
            # 防止不可信评论被 Excel 当成公式执行；原始 JSON 保留原文。
            writer.writerow({k: "'" + v if isinstance(v, str) and v.lstrip().startswith(("=", "+", "-", "@")) else v
                             for k, v in row.items()})


class RequestGate:
    """全局限制请求启动频率；同时控制客户端内部重试。"""
    def __init__(self, interval, stop):
        self.interval = interval
        self.stop = stop
        self.lock = threading.Lock()
        self.next_request = 0

    def enter(self):
        with self.lock:
            if self.stop.is_set():
                raise AccessRestricted("任务已停止")
            delay = max(0, self.next_request - time.monotonic())
            if self.stop.wait(delay):
                raise AccessRestricted("任务已停止")
            self.next_request = time.monotonic() + self.interval * random.uniform(1, 1.3)

class GatedSession(requests.Session):
    def __init__(self, gate):
        super().__init__()
        self.gate = gate

    def request(self, *args, **kwargs):
        self.gate.enter()
        response = super().request(*args, **kwargs)
        if response.status_code in (401, 403):
            self.gate.stop.set()
            raise AccessRestricted(f"HTTP {response.status_code}：访问受限，停止全部线程")
        return response

def make_client(args, gate):
    client = H5Client(args.url, interval=0, timeout=args.timeout, proxy=args.proxy)
    session = GatedSession(gate)
    session.headers.update(client.session.headers)
    session.proxies.update(client.session.proxies)
    client.session.close()
    client.session = session
    return client

def more_flag(value):
    if value in (True, 1, "1", "true"):
        return True
    if value in (False, 0, "0", "false"):
        return False
    raise ValueError("列表缺少有效 has_more，无法确认列表完整性")

def enumerate_site(client, max_pages, client_factory=None, list_workers=4):
    """只遍历前端公开入口，不扫描数字 ID、不绕过服务端分页限制。"""
    home = client.post("short-drama/home", {"feed_mode": "recommend", "limit": 20})
    if not isinstance(home, dict) or not isinstance(home.get("channels"), list):
        raise ValueError("首页缺少 channels，停止：需要核对 H5 接口")
    videos = {str(v["id"]): v for v in discover_videos(home)}
    associations = {}
    merge_lock = threading.Lock()

    def merge_videos(items, source):
        with merge_lock:
            for item in items:
                key = str(item["id"])
                videos.setdefault(key, item)
                if source:
                    associations.setdefault(key, set()).add(source)
    streams = [(f"频道 {c['id']} {c.get('name', '')}", "short-drama/feed",
                {"channel_id": c["id"], "category_id": 0, "feed_mode": "recommend", "limit": 20})
               for c in home["channels"] if isinstance(c, dict) and c.get("id")]
    streams += [(kind, "short-drama/theater/feed", {"scene": "theater", "content_type": kind,
                "channel": "recommend", "limit": 20}) for kind in ("ai_short_drama", "ai_comic")]
    # 每个频道的分类只在切换频道后的 home 响应中出现，不能仅遍历 category_id=0。
    discovery_errors = []
    for channel in home["channels"]:
        if not isinstance(channel, dict) or not channel.get("id"):
            continue
        try:
            channel_home = client.post("short-drama/home", {
                "channel_id": channel["id"], "category_id": 0,
                "feed_mode": "recommend", "limit": 20})
            if not isinstance(channel_home, dict) or not isinstance(channel_home.get("categories"), list):
                raise ValueError("频道首页缺少 categories")
            merge_videos(discover_videos(channel_home), channel.get("name", ""))
            for category in channel_home["categories"]:
                if isinstance(category, dict) and category.get("id"):
                    streams.append((f"频道{channel['id']} / {category.get('name', category['id'])}",
                                    "short-drama/feed", {"channel_id": channel["id"],
                                    "category_id": category["id"], "feed_mode": "recommend", "limit": 20}))
        except AccessRestricted:
            raise
        except (requests.RequestException, ValueError, TypeError, KeyError) as exc:
            discovery_errors.append({"入口": f"频道{channel['id']}分类发现", "正常结束": False,
                                     "结束原因": str(exc)})
    if not streams:
        raise ValueError("未发现可遍历视频流")
    statuses = discovery_errors
    def scan_stream_with_client(stream, stream_client):
        label, path, base = stream
        seen, offset = set(), 0
        state = {"入口": label, "接口": path, "页数": 0, "结束原因": "页数上限", "正常结束": False}
        try:
            for page in range(1, max_pages + 1):
                payload = dict(base, page=page)
                if path.endswith("theater/feed"):
                    payload["video_offset"] = offset
                data = stream_client.post(path, payload)
                if not isinstance(data, dict) or not isinstance(data.get("items"), list):
                    raise ValueError("列表结构变化：缺少 items")
                items = discover_videos(data["items"])
                ids = {str(item["id"]) for item in items}
                fresh = ids - seen
                merge_videos(items, label)
                state["页数"] = page
                LOG.info("发现 %s 第%d页：视频%d，全局去重%d", label, page, len(ids), len(videos))
                has_more = more_flag(data.get("has_more"))
                end_reason = str(data.get("end_reason") or "")
                if end_reason and end_reason not in ("end", "no_more", "exhausted"):
                    state["结束原因"] = "服务端结束原因：" + end_reason
                    break
                if not has_more:
                    state.update({"结束原因": "公开列表末页", "正常结束": True})
                    break
                if ids and not fresh:
                    state["结束原因"] = "重复页，未确认完整"
                    break
                if not data["items"]:
                    state["结束原因"] = "空页但 has_more=true"
                    break
                seen.update(ids)
                if path.endswith("theater/feed"):
                    next_offset = number(data.get("next_video_offset"))
                    if next_offset is None or next_offset < offset:
                        raise ValueError("无效 next_video_offset")
                    offset = next_offset
        except AccessRestricted:
            raise
        except (requests.RequestException, ValueError, TypeError, KeyError) as exc:
            state["结束原因"] = f"失败：{exc}"
        return state

    def run_stream(stream):
        # close the independently created session even when access is restricted
        if not client_factory:
            return scan_stream_with_client(stream, client)
        local_client = client_factory()
        try:
            return scan_stream_with_client(stream, local_client)
        finally:
            local_client.close()

    if client_factory:
        with ThreadPoolExecutor(max_workers=list_workers) as executor:
            for state in executor.map(run_stream, streams):
                statuses.append(state)
    else:
        for stream in streams:
            statuses.append(run_stream(stream))
    for key, video in videos.items():
        video["发现分类"] = ", ".join(sorted(associations.get(key, set())))
    return list(videos.values()), statuses

def scan_video(client, video, now, max_pages):
    """逐页聚合，不依赖服务端排序，不将回复数当成新增主评论。"""
    detail, errors = {}, []
    try:
        response = client.post("videos/detail", {"id": int(video["id"])})
        detail = response["item"]
        if not isinstance(detail, dict):
            raise ValueError("详情 item 不是对象")
    except (requests.RequestException, ValueError, TypeError, KeyError) as exc:
        detail = {}
        errors.append(f"详情失败：{exc}")
    seen, counts = set(), Counter()
    comment_rows = []
    latest, total, pages = None, None, 0
    reason, exhausted = "达到页数上限（未完整）", False
    daily = Counter()
    for page in range(1, max_pages + 1):
        try:
            data = client.post("videos/list-comment", {"mv_id": int(video["id"]), "page": page, "limit": 30})
            if not isinstance(data, dict) or not isinstance(data.get("list"), list):
                raise ValueError("评论结构变化：缺少 list")
            items = data["list"]
            pages = page
            total = number(data.get("total_count"))
            fresh = 0
            for item in items:
                key = comment_key(item)
                if key in seen:
                    continue
                seen.add(key)
                fresh += 1
                date = parse_time(item.get("created_at"))
                if date is None:
                    counts["invalid"] += 1
                elif date > now:
                    counts["future"] += 1
                else:
                    latest = max(latest, date) if latest else date
                    for days in (1, 3, 7):
                        if now - date <= timedelta(days=days):
                            counts[days] += 1
                    if now - date <= timedelta(days=7):
                        daily[date.date().isoformat()] += 1
                        _, extracted = analyze_video(video, detail, [item], None, "", "", now)
                        comment_rows.extend(extracted)
            if not items:
                exhausted = True
                reason = "已翻至空页"
                break
            if data.get("has_more") is False or data.get("has_more") == 0:
                exhausted = True
                reason = "已到末页"
                break
            if not fresh:
                reason = "重复页（未完整）"
                break
        except (requests.RequestException, ValueError, TypeError, KeyError) as exc:
            errors.append(f"评论第{page}页失败：{exc}")
            reason = "请求失败（未完整）"
            break
    summary, _ = analyze_video(video, detail, [], total, reason, "; ".join(errors), now)
    summary.update({"24h新增评论": counts[1], "3天内新增评论": counts[3], "7天内新增评论": counts[7],
                    "最新评论时间": latest.strftime("%Y-%m-%d %H:%M:%S") if latest else "",
                    "实际采集评论数": len(seen), "无效时间数": counts["invalid"], "未来时间数": counts["future"],
                    "评论请求页数": pages, "采集覆盖率": round(len(seen) / total, 4) if total else ""})
    summary["发现分类"] = video.get("发现分类", "")
    if not summary["标签"]:
        summary["标签"] = summary["发现分类"]
    complete = exhausted and not errors and not counts["invalid"] and not counts["future"] and (total is None or total == len(seen))
    summary["统计完整性"] = "可见主评论已遍历" if complete else "未确认完整，新增计数仅为已采集下界"
    summary["状态"] = "失败或部分失败" if errors else ("完成" if complete else "待核对")
    return {"summary": summary, "recent_daily": dict(daily), "comments": comment_rows}

def worker(args, gate, video, now):
    client = make_client(args, gate)
    try:
        result = scan_video(client, video, now, args.max_comment_pages)
        return result
    except AccessRestricted:
        gate.stop.set()
        raise
    finally:
        client.close()



def export_results(folder, manifest, results):
    rows = [result["summary"] for result in results]
    manifest["processed_videos"] = len(rows)
    manifest["incomplete_comment_videos"] = sum(row.get("状态") != "完成" for row in rows)
    rows.sort(key=lambda row: parse_time(row.get("最新评论时间")) or datetime.min.replace(tzinfo=TZ), reverse=True)
    cutoff = parse_time(manifest.get("cutoff")) or datetime.now(TZ)
    timestamp = cutoff.strftime("%Y%m%d_%H%M")
    summary_path = folder / f"full_site_master_data_{timestamp}.csv"
    extra_fields = list(dict.fromkeys(key for row in rows for key in row if key not in SUMMARY_FIELDS))
    write_csv(summary_path, rows, SUMMARY_FIELDS + extra_fields)
    comments = [row for result in results for row in result["comments"]]
    comments.sort(key=lambda row: parse_time(row.get(COMMENT_FIELDS[4])), reverse=True)
    write_csv(folder / f"full_site_comments_detailed_{timestamp}.csv", comments, COMMENT_FIELDS)
    comment_count = len(comments)
    draw_rankings(folder, rows, cutoff, manifest)
    LOG.info("已保存 %d 部视频指标、%d 条评论明细：%s", len(rows), comment_count, summary_path)
    LOG.info("明细仅包含截止时间前7天内的新增主评论，不保存更早的历史评论。中间数据仅驻留内存。")
    LOG.info("视频列表发现%d部，已处理%d部；评论未确认完整%d部；目录入口%s全部正常结束。",
             manifest.get("discovered", 0), len(rows), manifest["incomplete_comment_videos"],
             "已" if manifest.get("list_streams_exhausted") else "未")
    LOG.info("交付目录：%s；公开列表及主评论接口无法证明隐藏视频、删除评论和未采集回复的全覆盖。", folder)

def select_top10(rows, column):
    return sorted((row for row in rows if row[column] > 0),
                  key=lambda row: (-row[column], str(row.get("视频ID", ""))))[:10]


def draw_rankings(folder, rows, cutoff, manifest=None):
    import matplotlib
    matplotlib.use("Agg")
    import matplotlib.pyplot as plt

    with plt.rc_context({"font.sans-serif": ["Microsoft YaHei", "SimHei", "DejaVu Sans"],
                         "axes.unicode_minus": False}):
        for column, palette in (("24h新增评论", "Reds_r"), ("3天内新增评论", "Oranges_r"),
                                ("7天内新增评论", "YlOrBr_r")):
            top = select_top10(rows, column)
            fig, ax = plt.subplots(figsize=(16, 12))
            try:
                if top:
                    labels = [f"TOP{i + 1} {row['剧名']}" + (" *" if row.get("状态") != "完成" else "")
                              for i, row in enumerate(top)]
                    values = [row[column] for row in top]
                    colors = [plt.get_cmap(palette)(0.15 + i / max(len(top), 1) * 0.65) for i in range(len(top))]
                    bars = ax.barh(range(len(top)), values, color=colors)
                    ax.set_yticks(range(len(top)), labels)
                    ax.invert_yaxis()
                    ax.set_xlim(0, max(values) * 1.25)
                    for bar, value in zip(bars, values):
                        ax.text(value + max(values) * 0.01, bar.get_y() + bar.get_height() / 2,
                                f"+{value} 评论", va="center", fontsize=12, color="#c0392b")
                else:
                    ax.text(0.5, 0.5, "已采集数据中暂无新增评论", ha="center", va="center", transform=ax.transAxes, fontsize=20)
                    ax.set_yticks([])
                title = {"24h新增评论": "近24小时新增评论", "3天内新增评论": "近3天新增评论",
                         "7天内新增评论": "近7天新增评论"}[column]
                ax.set_title(f"黄果_H5：{title} TOP10", fontsize=24, pad=30)
                ax.set_xlabel("新增评论数量", fontsize=16)
                ax.set_axisbelow(True)
                ax.grid(axis="x", linestyle="--", alpha=0.4)
                fig.tight_layout()
                path = folder / f"full_site_{column}.png"
                fig.savefig(path, dpi=120)
                LOG.info("排行图已生成：%s", path)
            finally:
                plt.close(fig)

def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", default=ENTRY_URL)
    parser.add_argument("--workers", type=int, default=30, help="视频并发数，1至30，默认30；每部视频内部按页顺序采集")
    parser.add_argument("--list-workers", type=int, default=12, help="列表入口并发数，1至12，默认12；同一入口按页顺序采集")
    parser.add_argument("--interval", type=float, default=0.1, help="全局请求最小间隔秒数，所有线程共享，默认0.1；遇限流应调大")
    parser.add_argument("--timeout", type=float, default=20)
    parser.add_argument("--max-list-pages", type=int, default=10000)
    parser.add_argument("--max-comment-pages", type=int, default=10000)
    parser.add_argument("--limit-videos", type=int, default=0, help="0不限制；小规模试跑可设10")
    parser.add_argument("--proxy", default=os.environ.get("H5_PROXY"))
    parser.add_argument("--output", type=Path, default=Path(__file__).resolve().parent / "h5_full_site_realtime_results")
    args = parser.parse_args(argv)
    if not 1 <= args.workers <= 30 or not 1 <= args.list_workers <= 12 or args.interval < 0.1 or args.timeout <= 0 or min(args.max_list_pages, args.max_comment_pages) < 1 or args.limit_videos < 0:
        parser.error("workers=1..30；list-workers=1..12；interval>=0.1；timeout及页数须为正数；limit-videos>=0")
    # 启动时即检查绘图依赖，避免采集数小时后才发现无法生成交付图。
    try:
        import matplotlib
    except ImportError:
        parser.error("缺少 matplotlib，请用当前解释器运行：python -m pip install requests pycryptodome matplotlib")
    logging.basicConfig(level=logging.INFO, stream=sys.stdout, format="%(asctime)s %(levelname)s %(message)s")
    folder = args.output.resolve() / datetime.now(TZ).strftime("%Y%m%d_%H%M%S_%f")
    folder.mkdir(parents=True, exist_ok=True)
    results = []
    LOG.info("开始请求真实 H5 接口；结果目录：%s", folder)
    LOG.info("并发%d线程；全局请求间隔至少%.2f秒（含随机抖动），增加线程不会突破全局限速。", args.workers, args.interval)
    LOG.info("视频目录使用%d线程并行分页；不会因全局去重数量暂时不增加而跳过尚未结束的分类。", args.list_workers)
    LOG.info("先发现视频列表，再逐部采集评论；CSV 和 PNG 在任务结束或正常中断后导出。")
    stop = threading.Event()
    gate = RequestGate(args.interval, stop)
    client = make_client(args, gate)
    manifest = {}
    interrupted = False
    try:
        now = datetime.now(TZ)
        videos, statuses = enumerate_site(client, args.max_list_pages,
                                          client_factory=lambda: make_client(args, gate),
                                          list_workers=args.list_workers)
        manifest = {"url": args.url, "cutoff": now.isoformat(), "streams": statuses,
                    "format_version": 2,
                    "scope": "H5公开频道及AI视频流；不能保证服务端未公开、登录限定或推荐流未返回的视频全覆盖",
                    "discovered": len(videos), "video_limit": args.limit_videos,
                    "list_streams_exhausted": all(s["正常结束"] for s in statuses)}
    
        if not videos or now is None:
            raise ValueError("无可采集视频或统计时间无效")
        selected = videos[:args.limit_videos] if args.limit_videos else videos
        LOG.info("发现%d部视频，本次选择%d部，并发%d；中间数据仅在内存，不写临时缓存。", len(videos), len(selected), args.workers)
        todo = iter(selected)
        executor = ThreadPoolExecutor(max_workers=args.workers)
        pending = {}
        done_count = 0
        try:
            def submit_next():
                video = next(todo, None)
                if video is not None and not stop.is_set():
                    pending[executor.submit(worker, args, gate, video, now)] = video
            for _ in range(args.workers):
                submit_next()
            while pending:
                finished, _ = wait(pending, return_when=FIRST_COMPLETED)
                for future in finished:
                    video = pending.pop(future)
                    result = future.result()
                    results.append(result)
                    done_count += 1
                    s = result["summary"]
                    LOG.info("本次完成%d ID=%s %s 24h=%d 3天=%d 7天=%d %s", done_count, video["id"],
                             s["剧名"], s["24h新增评论"], s["3天内新增评论"], s["7天内新增评论"], s["状态"])
                    LOG.info("总进度：已保存%d/%d部", len(results), len(selected))
                    if s["状态"] != "完成":
                        LOG.info("  已采集%s条 / 接口总数%s；%s。待核对不是程序报错，不代表完整统计。",
                                 s["实际采集评论数"], s["评论列表接口总数"], s["分页状态"])
                    submit_next()
        finally:
            stop.set()
            for future in pending:
                future.cancel()
            executor.shutdown(wait=True, cancel_futures=True)
    except (AccessRestricted, KeyboardInterrupt, requests.RequestException, ValueError, OSError, KeyError) as exc:
        interrupted = True
        LOG.error("任务中断：%s；将导出已完成部分。不保存断点，重新运行会重新采集。", exc)
    finally:
        client.close()
        if manifest:
            export_results(folder, manifest, results)
    return 1 if interrupted else 0

if __name__ == "__main__":
    raise SystemExit(main())
