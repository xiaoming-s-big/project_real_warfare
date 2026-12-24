"""H5 评论采集与分析。仅请求指定 H5，不混用 huangguoai.com 数据。"""
import argparse
import base64
import csv
import hashlib
import html
import json
import logging
import os
import random
import time
from collections import Counter
from datetime import datetime, timedelta, timezone
from pathlib import Path
from urllib.parse import urlsplit

import requests
from Crypto.Cipher import AES
from Crypto.Util.Padding import pad, unpad

ENTRY_URL = "https://p2.tdaqmiff.cc/?hgdj_aff=ac4Ea&trace_id=11a1e2691f9ad820"
# H5 main.dart.js 中 dhl/dhk 使用的公开客户端协议参数，不是 App GCM 协议。
KEY = b"MZWoFXxL7t5S0XdY"
IV = b"ZhsuMTpBuUdpcGkL"
TZ = timezone(timedelta(hours=8))
LOG = logging.getLogger("h5")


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


def collect_comments(client, video_id, max_pages):
    comments, seen = [], set()
    total = None
    for page in range(1, max_pages + 1):
        try:
            data = client.post("videos/list-comment", {"mv_id": int(video_id), "page": page, "limit": 20})
            if not isinstance(data, dict) or not isinstance(data.get("list"), list):
                raise ValueError("评论响应结构变更：预期 list/total/has_more")
            items = data["list"]
            total = number(data.get("total_count"))
            added = 0
            for item in items:
                key = comment_key(item)
                if key not in seen:
                    seen.add(key)
                    comments.append(item)
                    added += 1
            if data.get("has_more") is False or data.get("has_more") == 0:
                return comments, total, "已到末页", ""
            if total is not None and len(comments) >= total:
                return comments, total, "已达到接口总数", ""
            if not items:
                return comments, total, "空页（完整性待核对）", ""
            if not added:
                return comments, total, "重复页（未完整）", ""
        except (requests.RequestException, ValueError, TypeError, KeyError) as exc:
            return comments, total, "评论请求失败（未完整）", f"第 {page} 页：{exc}"
    return comments, total, "达到页数上限（未完整）", ""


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
                     "内容": comment.get("comment", comment.get("content", "")),
                     "评论时间": date.isoformat(sep=" ") if date else comment.get("created_at", ""),
                     "地区": comment.get("cityname") or comment.get("ipstr", ""),
                     "点赞数": comment.get("like_num", ""), "回复数": comment.get("reply_count", ""),
                     "用户ID": comment.get("uid", user.get("uid", ""))})
    reported = number(info.get("comment", info.get("comment_count")))
    summary = {"视频ID": video_id, "剧名": title, "标签": tags,
               "评分": info.get("score", ""),
               "总播放量": info.get("real_view", ""),
               "热度heat": info.get("heat", ""),
               "总评论数": reported, "评论列表接口总数": total,
               "上线时间": parse_time(info.get("created_at")).isoformat(sep=" ") if parse_time(info.get("created_at")) else "", "集数": info.get("episode_count", ""),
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
        writer = csv.DictWriter(file, fieldnames=fields)
        writer.writeheader()
        for row in rows:
            # 防止不可信评论被 Excel 当成公式执行；原始 JSON 保留原文。
            writer.writerow({k: "'" + v if isinstance(v, str) and v.lstrip().startswith(("=", "+", "-", "@")) else v
                             for k, v in row.items()})


def save_analysis(output, summaries, comments, raw, now, entry_url):
    output.mkdir(parents=True, exist_ok=False)
    summaries.sort(key=lambda row: (row["24h新增评论"], row["总评论数"] or 0), reverse=True)
    write_csv(output / "h5_summary.csv", summaries)
    write_csv(output / "h5_comments.csv", comments, ["视频ID", "剧名", "评论ID", "内容", "评论时间", "地区", "点赞数", "回复数", "用户ID"])
    daily, regions = Counter(), Counter()
    for row in comments:
        date = parse_time(row["评论时间"])
        if date and date <= now:
            daily[date.date().isoformat()] += 1
        regions[row["地区"] or "未知"] += 1
    daily_rows = [{"日期": key, "采集评论数": value} for key, value in sorted(daily.items())]
    region_rows = [{"地区": key, "采集评论数": value} for key, value in regions.most_common()]
    write_csv(output / "h5_daily.csv", daily_rows, ["日期", "采集评论数"])
    write_csv(output / "h5_regions.csv", region_rows, ["地区", "采集评论数"])
    (output / "raw.json").write_text(json.dumps(raw, ensure_ascii=False, indent=2), encoding="utf-8")

    def table(rows, fields):
        headers = "".join(f"<th>{html.escape(field)}</th>" for field in fields)
        body = "".join("<tr>" + "".join(f"<td>{html.escape(str(row.get(field, '')))}</td>" for field in fields) + "</tr>" for row in rows)
        return f"<div class='scroll'><table><tr>{headers}</tr>{body}</table></div>"

    def bars(rows, label, value):
        maximum = max((row[value] for row in rows), default=1) or 1
        return "".join(f"<p>{html.escape(str(row[label]))} <b>{row[value]}</b><br>"
                       f"<span style='display:block;background:#4285f4;height:14px;width:{row[value]/maximum*100:.2f}%'></span></p>" for row in rows)

    report = """<!doctype html><html lang='zh-CN'><meta charset='utf-8'><title>H5 评论分析</title>
<style>body{font-family:Arial,'Microsoft YaHei';max-width:1200px;margin:30px auto;padding:16px;color:#25324a}table{border-collapse:collapse;width:100%}td,th{border:1px solid #ddd;padding:9px;white-space:nowrap}th{background:#eef3fa}.scroll{overflow:auto}.note{background:#fff3cd;padding:18px}</style>
<h1>H5 评论指标分析</h1>"""
    report += f"<p>数据源：{html.escape(entry_url)}<br>统计截止：{now.isoformat(sep=' ')}；剧集 {len(summaries)} 部；实际采集 {len(comments)} 条评论。</p>"
    report += "<p class='note'>24h/3天/7天为本次实际采集评论中的滚动窗口计数，非两次快照差值。未抓完整、删除、审核及接口口径差异可能导致低估；不包含未单独采集的回复。仅代表指定ID或首页发现的样本，不代表全站。H5 的 heat 仅记为热度，不擅自当成播放量；缺失指标留空。时间无时区时按北京时间解释。</p>"
    report += "<h2>今日评论榜（采集样本）</h2>" + bars(summaries[:15], "剧名", "24h新增评论")
    report += "<h2>剧集汇总</h2>" + table(summaries, list(summaries[0]) if summaries else [])
    report += "<h2>每日评论趋势</h2>" + bars(daily_rows, "日期", "采集评论数")
    report += "<h2>地区分布</h2>" + table(region_rows, ["地区", "采集评论数"])
    (output / "report.html").write_text(report + "</html>", encoding="utf-8")



"""遍历 H5 公开视频列表，并发统计 24h/3天/7天新增主评论；不会自动运行。"""
import argparse
import html
import json
import logging
import os
import random
import threading
import time
from collections import Counter
from concurrent.futures import ThreadPoolExecutor, wait, FIRST_COMPLETED
from datetime import datetime, timedelta
from pathlib import Path

import requests


LOG = logging.getLogger("h5_site")


def atomic_json(path, data):
    temporary = path.with_suffix(".tmp")
    temporary.write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")
    temporary.replace(path)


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


def enumerate_site(client, max_pages):
    """只遍历前端公开入口，不扫描数字 ID、不绕过服务端分页限制。"""
    home = client.post("short-drama/home", {"feed_mode": "recommend", "limit": 20})
    if not isinstance(home, dict) or not isinstance(home.get("channels"), list):
        raise ValueError("首页缺少 channels，停止：需要核对 H5 接口")
    videos = {str(v["id"]): v for v in discover_videos(home)}
    streams = [(f"频道 {c['id']} {c.get('name', '')}", "short-drama/feed",
                {"channel_id": c["id"], "category_id": 0, "feed_mode": "recommend", "limit": 20})
               for c in home["channels"] if isinstance(c, dict) and c.get("id")]
    streams += [(kind, "short-drama/theater/feed", {"scene": "theater", "content_type": kind,
                "channel": "recommend", "limit": 20}) for kind in ("ai_short_drama", "ai_comic")]
    if not streams:
        raise ValueError("未发现可遍历视频流")
    statuses = []
    for label, path, base in streams:
        seen, offset = set(), 0
        state = {"入口": label, "接口": path, "页数": 0, "结束原因": "页数上限", "正常结束": False}
        try:
            for page in range(1, max_pages + 1):
                payload = dict(base, page=page)
                if path.endswith("theater/feed"):
                    payload["video_offset"] = offset
                data = client.post(path, payload)
                if not isinstance(data, dict) or not isinstance(data.get("items"), list):
                    raise ValueError("列表结构变化：缺少 items")
                items = discover_videos(data["items"])
                ids = {str(item["id"]) for item in items}
                fresh = ids - seen
                for item in items:
                    videos.setdefault(str(item["id"]), item)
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
        statuses.append(state)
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
                _, extracted = analyze_video(video, detail, [item], None, "", "", now)
                comment_rows.extend(extracted)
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
                    "最新评论时间": latest.isoformat(sep=" ") if latest else "",
                    "实际采集评论数": len(seen), "无效时间数": counts["invalid"], "未来时间数": counts["future"],
                    "评论请求页数": pages, "采集覆盖率": round(len(seen) / total, 4) if total else ""})
    complete = exhausted and not errors and not counts["invalid"] and (total is None or total == len(seen))
    summary["统计完整性"] = "可见主评论已遍历" if complete else "未确认完整，新增计数仅为已采集下界"
    summary["状态"] = "失败或部分失败" if errors else ("完成" if complete else "待核对")
    return {"summary": summary, "recent_daily": dict(daily), "comments": comment_rows}


def worker(args, gate, video, now, folder):
    client = make_client(args, gate)
    try:
        result = scan_video(client, video, now, args.max_comment_pages)
        atomic_json(folder / f"{int(video['id'])}.json", result)
        return result
    except AccessRestricted:
        gate.stop.set()
        raise
    finally:
        client.close()


def export_results(folder, manifest):
    results = [json.loads(path.read_text(encoding="utf-8")) for path in sorted((folder / "videos").glob("*.json"))]
    rows = [r["summary"] for r in results]
    rows.sort(key=lambda row: row.get("最新评论时间", ""), reverse=True)
    cutoff = parse_time(manifest.get("cutoff")) or datetime.now(TZ)
    timestamp = cutoff.strftime("%Y%m%d_%H%M")
    summary_path = folder / f"full_site_master_data_{timestamp}.csv"
    write_csv(summary_path, rows)
    comments = [comment for result in results for comment in result.get("comments", [])]
    comments.sort(key=lambda row: parse_time(row.get("评论时间")) or datetime.min.replace(tzinfo=TZ), reverse=True)
    write_csv(folder / f"full_site_comments_detailed_{timestamp}.csv", comments,
              ["视频ID", "剧名", "评论ID", "内容", "评论时间", "地区", "点赞数", "回复数", "用户ID"])
    if any("comments" not in result for result in results):
        LOG.warning("旧版缓存未保存评论正文，对应视频不会出现在评论明细中；指标仍保留。完整明细需要新任务重新采集。")
    atomic_json(folder / "discovery_status.json", manifest)
    draw_rankings(folder, rows, cutoff)
    LOG.info("已保存 %d 部视频指标、%d 条评论明细：%s", len(rows), len(comments), summary_path)


def draw_rankings(folder, rows, cutoff):
    import matplotlib
    matplotlib.use("Agg")
    import matplotlib.pyplot as plt

    with plt.rc_context({"font.sans-serif": ["Microsoft YaHei", "SimHei", "DejaVu Sans"],
                         "axes.unicode_minus": False}):
        for column, palette in (("24h新增评论", "Reds_r"), ("3天内新增评论", "Oranges_r"),
                                ("7天内新增评论", "YlOrBr_r")):
            top = sorted((row for row in rows if row[column] > 0), key=lambda row: row[column], reverse=True)[:15]
            fig, ax = plt.subplots(figsize=(16, 12))
            try:
                if top:
                    labels = [f"TOP{i + 1} {row['剧名']}" for i, row in enumerate(top)]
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
                ax.set_title(f"H5短剧：{column} TOP15", fontsize=24, pad=30)
                ax.set_xlabel("新增主评论数量（已采集数据）", fontsize=16)
                ax.set_axisbelow(True)
                ax.grid(axis="x", linestyle="--", alpha=0.4)
                fig.text(0.5, 0.015, f"统计截止：{cutoff:%Y-%m-%d %H:%M:%S}  |  公开列表不保证全站覆盖；未完整采集的计数为下界，详见指标CSV。",
                         ha="center", fontsize=10)
                fig.tight_layout(rect=(0, 0.04, 1, 1))
                path = folder / f"full_site_{column}.png"
                fig.savefig(path, dpi=120)
                LOG.info("排行图已生成：%s", path)
            finally:
                plt.close(fig)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", default=ENTRY_URL)
    parser.add_argument("--workers", type=int, default=4, help="视频并发数，1至16")
    parser.add_argument("--interval", type=float, default=0.5, help="全局请求最小间隔秒数，所有线程共享")
    parser.add_argument("--timeout", type=float, default=20)
    parser.add_argument("--max-list-pages", type=int, default=10000)
    parser.add_argument("--max-comment-pages", type=int, default=10000)
    parser.add_argument("--limit-videos", type=int, default=0, help="0不限制；小规模试跑可设10")
    parser.add_argument("--proxy", default=os.environ.get("H5_PROXY"))
    parser.add_argument("--output", type=Path, default=Path(__file__).resolve().parent / "h5_site_results")
    parser.add_argument("--resume", type=Path, help="继续已有结果目录，沿用原统计截止时间和视频目录")
    args = parser.parse_args(argv)
    if not 1 <= args.workers <= 16 or args.interval < 0.1 or args.timeout <= 0 or min(args.max_list_pages, args.max_comment_pages) < 1 or args.limit_videos < 0:
        parser.error("workers=1..16；interval>=0.1；timeout及页数须为正数；limit-videos>=0")
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(message)s")
    folder = args.resume.resolve() if args.resume else args.output.resolve() / datetime.now(TZ).strftime("%Y%m%d_%H%M%S_%f")
    folder.mkdir(parents=True, exist_ok=True)
    (folder / "videos").mkdir(exist_ok=True)
    handler = logging.FileHandler(folder / "run.log", encoding="utf-8")
    handler.setFormatter(logging.Formatter("%(asctime)s %(levelname)s %(message)s"))
    logging.getLogger().addHandler(handler)
    stop = threading.Event()
    gate = RequestGate(args.interval, stop)
    client = make_client(args, gate)
    manifest = {}
    interrupted = False
    try:
        if args.resume:
            manifest = json.loads((folder / "discovery_status.json").read_text(encoding="utf-8"))
            if manifest["url"] != args.url:
                raise ValueError("续跑 URL 与原任务不同")
            now = parse_time(manifest["cutoff"])
            videos = json.loads((folder / "catalog.json").read_text(encoding="utf-8"))
        else:
            now = datetime.now(TZ)
            videos, statuses = enumerate_site(client, args.max_list_pages)
            manifest = {"url": args.url, "cutoff": now.isoformat(), "streams": statuses,
                        "scope": "H5公开频道及AI视频流；不能保证服务端未公开、登录限定或推荐流未返回的视频全覆盖",
                        "discovered": len(videos), "video_limit": args.limit_videos,
                        "list_streams_exhausted": all(s["正常结束"] for s in statuses)}
            atomic_json(folder / "catalog.json", videos)
            atomic_json(folder / "discovery_status.json", manifest)
        if not videos or now is None:
            raise ValueError("无可采集视频或统计时间无效")
        selected = videos[:args.limit_videos] if args.limit_videos else videos
        todo = iter(v for v in selected if not (folder / "videos" / f"{int(v['id'])}.json").exists())
        executor = ThreadPoolExecutor(max_workers=args.workers)
        pending = {}
        done_count = 0
        try:
            def submit_next():
                video = next(todo, None)
                if video is not None and not stop.is_set():
                    pending[executor.submit(worker, args, gate, video, now, folder / "videos")] = video
            for _ in range(args.workers):
                submit_next()
            while pending:
                finished, _ = wait(pending, return_when=FIRST_COMPLETED)
                for future in finished:
                    video = pending.pop(future)
                    result = future.result()
                    done_count += 1
                    s = result["summary"]
                    LOG.info("本次完成%d ID=%s %s 24h=%d 3天=%d 7天=%d %s", done_count, video["id"],
                             s["剧名"], s["24h新增评论"], s["3天内新增评论"], s["7天内新增评论"], s["状态"])
                    submit_next()
        finally:
            stop.set()
            for future in pending:
                future.cancel()
            executor.shutdown(wait=True, cancel_futures=True)
    except (AccessRestricted, KeyboardInterrupt, requests.RequestException, ValueError, OSError, KeyError) as exc:
        interrupted = True
        LOG.error("任务中断：%s；已完成视频保留，可使用 --resume", exc)
    finally:
        client.close()
        if manifest:
            export_results(folder, manifest)
        logging.getLogger().removeHandler(handler)
        handler.close()
    return 1 if interrupted else 0


if __name__ == "__main__":
    raise SystemExit(main())