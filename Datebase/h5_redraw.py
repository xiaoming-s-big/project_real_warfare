"""从 H5 汇总 CSV 离线重绘三张排行榜，不请求网络、不修改原始数据。"""
import argparse
import csv
from datetime import datetime
from pathlib import Path

from h5_collect import SUMMARY_FIELDS, draw_rankings, parse_time


def redraw(source, output):
    source, output = Path(source), Path(output)
    with source.open(encoding="utf-8-sig", newline="") as stream:
        reader = csv.DictReader(stream)
        required = [SUMMARY_FIELDS[0], SUMMARY_FIELDS[1], *SUMMARY_FIELDS[9:12], "统计截止时间"]
        missing = set(required) - set(reader.fieldnames or [])
        if missing:
            raise ValueError(f"汇总 CSV 缺少字段：{', '.join(sorted(missing))}")
        rows = list(reader)
    if not rows:
        raise ValueError("汇总 CSV 没有数据")
    cutoffs = {parse_time(row["统计截止时间"]) for row in rows}
    if None in cutoffs or len(cutoffs) != 1:
        raise ValueError("统计截止时间无效或不一致，不能合并绘图")
    ids = [row[SUMMARY_FIELDS[0]] for row in rows]
    if len(ids) != len(set(ids)):
        raise ValueError("汇总 CSV 存在重复视频 ID")
    for row in rows:
        for column in SUMMARY_FIELDS[9:12]:
            row[column] = int(row[column])
            if row[column] < 0:
                raise ValueError("新增评论数量不能为负数")
    output.mkdir(parents=True, exist_ok=True)
    # CSV 只证明已处理视频数，不推断目录发现总数或全站覆盖。
    draw_rankings(output, rows, cutoffs.pop())
    return len(rows)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path, help="采集生成的 master_data 汇总 CSV")
    parser.add_argument("--output", type=Path, help="新图片目录，默认在 CSV 同级新建时间戳目录")
    args = parser.parse_args(argv)
    output = args.output or args.source.parent / ("redrawn_" + datetime.now().strftime("%Y%m%d_%H%M%S"))
    count = redraw(args.source, output)
    print(f"已基于 {count} 部黄果_H5 视频的采集数据重绘三张图片：{output.resolve()}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())