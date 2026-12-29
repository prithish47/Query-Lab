import io
import json
import unittest
from statistics import median
from unittest.mock import patch
from wsgiref.util import setup_testing_defaults

import app
import engine


def post(body, mime="application/json"):
    env = {}
    setup_testing_defaults(env)
    env.update(REQUEST_METHOD="POST", PATH_INFO="/api/run", CONTENT_TYPE=mime,
               CONTENT_LENGTH=str(len(body)))
    env["wsgi.input"] = io.BytesIO(body)
    statuses = []
    data = b"".join(app.app(env, lambda status, headers, exc=None: statuses.append(status)))
    return int(statuses[0][:3]), json.loads(data)


class Protocol(unittest.TestCase):
    def test_matrix(self):
        for scenario in engine.QUERIES:
            for skew in (10, 90):
                fingerprints = set()
                for strategy in ("tenant", "compound", "covering"):
                    config = dict(engine.DEFAULT, scenario=scenario, skew=skew,
                                  strategy=strategy, rows=10000)
                    report = engine.run(config)
                    fingerprints.add(report["digest"])
                    for side in ("baseline", "candidate"):
                        path = report[side]
                        self.assertTrue(path["plan"])
                        self.assertEqual(len(path["reads_ms"]), 8)
                        self.assertEqual(len(path["writes_ms"]), 8)
                        self.assertEqual(median(path["reads_ms"]), path["median_ms"])
                        self.assertEqual(median(path["writes_ms"]), path["write_ms"])
                    a, b = report["baseline"], report["candidate"]
                    self.assertEqual(report["speedup"], a["median_ms"] / b["median_ms"])
                    self.assertGreater(b["bytes"], a["bytes"])
                    if scenario == "feed" and strategy == "compound":
                        self.assertLess(b["vm_steps"], a["vm_steps"])
                self.assertEqual(len(fingerprints), 1)

    def test_mismatch(self):
        with patch.dict(engine.QUERIES, feed="SELECT name FROM sqlite_master WHERE ? ORDER BY name"):
            with self.assertRaisesRegex(RuntimeError, "diverged"):
                engine.run(dict(engine.DEFAULT, rows=10000))

    def test_rollback(self):
        with engine.sqlite3.connect(":memory:") as db:
            db.execute(engine.SCHEMA)
            engine.write_batch(db, [(1, 1, "paid", 0, 20, 1)])
            self.assertEqual(db.execute("SELECT count(*) FROM orders").fetchone(), (0,))
        db.close()


class Endpoint(unittest.TestCase):
    payload = json.dumps(dict(engine.DEFAULT, rows=10000)).encode()

    def setUp(self):
        app.starts.clear()

    def test_invalid(self):
        with patch.object(engine, "run") as run:
            for changes in [dict(seed=True), dict(rows=1000000), dict(sql="SELECT 1"),
                            dict(strategy=[]), dict(skew=50.0), dict(scenario="")]:
                self.assertEqual(post(json.dumps(dict(engine.DEFAULT, **changes)).encode())[0], 400)
            self.assertEqual(post(b"{")[0], 400)
            self.assertEqual(post(b"x" * 5000)[0], 413)
            self.assertEqual(post(self.payload, "text/plain")[0], 415)
            run.assert_not_called()

    def test_recovery(self):
        with app.slot:
            self.assertEqual(post(self.payload)[0], 409)
        with patch.object(engine, "run", side_effect=TimeoutError):
            self.assertEqual(post(self.payload)[0], 503)
        status, report = post(self.payload)
        self.assertEqual(status, 200)
        self.assertEqual(report["count"], 50)
        app.starts.extend([app.monotonic()] * 30)
        self.assertEqual(post(self.payload)[0], 429)
        self.assertFalse(app.slot.locked())

    def test_deadline(self):
        with self.assertRaises(TimeoutError):
            engine.run(engine.DEFAULT, timeout=0)

    def test_quota_expiry(self):
        app.starts.extend([100.0] * 30)
        with patch.object(app, "monotonic", side_effect=[159.99, 160.0]):
            with patch.object(engine, "run", return_value={"ok": True}) as run:
                self.assertEqual(post(self.payload)[0], 429)
                self.assertEqual(post(self.payload)[0], 200)
                run.assert_called_once()
