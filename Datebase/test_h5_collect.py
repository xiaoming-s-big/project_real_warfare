import csv
import tempfile
import threading
import unittest
from datetime import datetime, timedelta
from pathlib import Path
from unittest.mock import Mock, patch

import h5_collect as c


class CollectorTests(unittest.TestCase):
    def test_main_only_keeps_five_deliverables(self):
        now = datetime.now(c.TZ)
        client = Mock()
        client.post.side_effect = [{"item": {"title": "测试剧"}},
                                   {"list": [], "total_count": 0, "has_more": False}]
        result = c.scan_video(client, {"id": 10}, now, 1)
        def worker(args, gate, video, cutoff):
            return result
        with tempfile.TemporaryDirectory() as directory:
            with patch.object(c, "make_client", return_value=Mock()), \
                 patch.object(c, "enumerate_site", return_value=([{"id": 10}], [{"正常结束": True}])), \
                 patch.object(c, "worker", side_effect=worker):
                self.assertEqual(c.main(["--output", directory]), 0)
            folder = next(Path(directory).iterdir())
            self.assertEqual(len(list(folder.iterdir())), 5)
            self.assertEqual(len(list(folder.glob("*.csv"))), 2)
            self.assertEqual(len(list(folder.glob("*.png"))), 3)

    def test_windows_and_recent_export(self):
        now = datetime(2026, 12, 17, 12, tzinfo=c.TZ)
        dates = [now, now - timedelta(days=1), now - timedelta(days=3),
                 now - timedelta(days=7), now - timedelta(days=8), now + timedelta(seconds=1)]
        items = [{"id": i, "created_at": date.isoformat(), "comment": "真实接口格式测试"}
                 for i, date in enumerate(dates)]
        client = Mock()
        client.post.side_effect = [{"item": {"title": "测试剧"}},
                                   {"list": items, "total_count": 6, "has_more": False}]
        result = c.scan_video(client, {"id": 10}, now, 10)
        self.assertEqual([result["summary"][k] for k in ("24h新增评论", "3天内新增评论", "7天内新增评论")], [2, 3, 4])
        self.assertEqual(len(result["comments"]), 4)
        with tempfile.TemporaryDirectory() as directory:
            folder = Path(directory)
            c.export_results(folder, {"cutoff": now.isoformat(), "discovered": 1}, [result])
            self.assertEqual(len(list(folder.glob("*.png"))), 3)
            self.assertEqual(len(list(folder.glob("*.csv"))), 2)
            with next(folder.glob("full_site_master_data_*.csv")).open(encoding="utf-8-sig", newline="") as stream:
                reader = csv.DictReader(stream)
                self.assertEqual(reader.fieldnames[:13], c.SUMMARY_FIELDS)
                self.assertEqual(next(reader)["7天内新增评论"], "4")
            with next(folder.glob("full_site_comments_detailed_*.csv")).open(encoding="utf-8-sig", newline="") as stream:
                reader = csv.DictReader(stream)
                self.assertEqual(reader.fieldnames[:6], ["视频ID", "剧名", "评论人", "内容", "评论时间", "地区"])
                self.assertEqual(len(list(reader)), 4)

    def test_top10(self):
        rows = [{"视频ID": i, "24h新增评论": i} for i in range(20)]
        top = c.select_top10(rows, "24h新增评论")
        self.assertEqual(len(top), 10)
        self.assertEqual([r["视频ID"] for r in top], list(range(19, 9, -1)))

    def test_category_discovery(self):
        client = Mock()
        def post(path, payload):
            if path == "short-drama/home":
                if "channel_id" in payload:
                    return {"categories": [{"id": 556, "name": "全部"}]}
                return {"channels": [{"id": 83}]}
            return {"items": [{"id": 1, "title": "剧", "comment_count": 1}], "has_more": False}
        client.post.side_effect = post
        videos, statuses = c.enumerate_site(client, 10)
        self.assertEqual(len(videos), 1)
        self.assertTrue(all(s["正常结束"] for s in statuses))
        self.assertTrue(any(call.args[1].get("category_id") == 556 for call in client.post.call_args_list))

    def test_parallel_discovery_owns_sessions(self):
        client = Mock()
        client.post.side_effect = [{"channels": [{"id": 83}]}, {"categories": []}]
        sessions = []
        barrier = threading.Barrier(3, timeout=5)
        def factory():
            session = Mock()
            def post(path, payload):
                barrier.wait()
                return {"items": [{"id": 1, "title": "剧", "comment_count": 1}], "has_more": False}
            session.post.side_effect = post
            sessions.append(session)
            return session
        videos, statuses = c.enumerate_site(client, 2, client_factory=factory, list_workers=3)
        self.assertEqual(len(videos), 1)
        self.assertEqual(len(statuses), 3)
        self.assertEqual(len(sessions), 3)
        for session in sessions:
            session.close.assert_called_once()


if __name__ == "__main__":
    unittest.main()