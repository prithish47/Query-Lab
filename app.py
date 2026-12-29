"""Single-process public demo. No user SQL or persistent server state."""
import json
import logging
from collections import deque
from pathlib import Path
from threading import Lock
from time import monotonic

from bottle import Bottle, request, response, static_file
from waitress import serve

import engine

app = Bottle()
assets = Path(__file__).parent.resolve() / "static"
slot = Lock()
starts = deque()


@app.hook("after_request")
def headers():
    response.set_header("Content-Security-Policy",
                        "default-src 'self'; style-src 'self' 'unsafe-inline'; "
                        "frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
    response.set_header("X-Content-Type-Options", "nosniff")
    response.set_header("Cache-Control", "no-store")


@app.get("/")
def index():
    return static_file("index.html", root=str(assets))


@app.get("/static/<name>")
def asset(name):
    return static_file(name, root=str(assets))


@app.get("/health")
def health():
    return {"status": "ok", "busy": slot.locked()}


def error(status, message):
    response.status = status
    return {"error": message}


@app.post("/api/run")
def benchmark():
    if request.content_type.split(";")[0] != "application/json":
        return error(415, "Send JSON.")
    if not 0 < request.content_length <= 4096:
        return error(413, "Expected a JSON body up to 4096 bytes.")
    try:
        config = json.loads(request.body.read())
        engine.validate(config)
    except (ValueError, RecursionError):
        return error(400, "Invalid experiment settings.")
    if not slot.acquire(blocking=False):
        return error(409, "Another experiment is running. Retry shortly.")
    try:
        now = monotonic()
        while starts and starts[0] <= now - 60:
            starts.popleft()
        if len(starts) >= 30:
            response.set_header("Retry-After", "60")
            return error(429, "Lab at capacity. Retry in one minute.")
        starts.append(now)
        return engine.run(config)
    except TimeoutError:
        return error(503, "Time budget exceeded. Try fewer rows.")
    except Exception:
        logging.exception("Benchmark failed")
        return error(500, "Experiment failed. Results withheld.")
    finally:
        slot.release()


if __name__ == "__main__":
    import argparse

    parser = argparse.ArgumentParser()
    parser.add_argument("--host", default="127.0.0.1")
    args = parser.parse_args()
    serve(app, host=args.host, port=8000, threads=4, connection_limit=32,
          max_request_body_size=8192, max_request_header_size=8192,
          channel_timeout=20, cleanup_interval=5)
