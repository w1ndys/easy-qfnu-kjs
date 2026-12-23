#!/usr/bin/env python3
"""Open-loop mixed public API load for the isolated production drill."""

import argparse
import collections
import http.client
import json
import math
import queue
import ssl
import threading
import time
from datetime import datetime
from pathlib import Path
from urllib.parse import urlencode, urlparse
from zoneinfo import ZoneInfo


MIX = (
    ("context", 10),
    ("catalog", 10),
    ("available", 25),
    ("day", 20),
    ("details", 15),
    ("screen", 20),
)
BUSINESS_CODES = {
    "invalid_argument",
    "not_found",
    "no_published_data",
    "snapshot_expired",
    "date_out_of_coverage",
    "invalid_block",
    "invalid_block_range",
}


def choose_endpoint(number):
    slot = number % 100
    cumulative = 0
    for name, weight in MIX:
        cumulative += weight
        if slot < cumulative:
            return name
    raise AssertionError("invalid mix")


def percentile(values, fraction):
    if not values:
        return 0.0
    ordered = sorted(values)
    rank = max(0, math.ceil(len(ordered) * fraction) - 1)
    return round(ordered[rank], 3)


def summarize(samples):
    durations = [item["elapsed_ms"] for item in samples]
    statuses = collections.Counter(str(item["status"]) for item in samples)
    error_codes = collections.Counter(
        item["error_code"] for item in samples if item["error_code"]
    )
    categories = collections.Counter(item["category"] for item in samples)
    return {
        "count": len(samples),
        "p50_ms": percentile(durations, 0.50),
        "p95_ms": percentile(durations, 0.95),
        "p99_ms": percentile(durations, 0.99),
        "max_ms": round(max(durations), 3) if durations else 0.0,
        "status_counts": dict(sorted(statuses.items())),
        "error_codes": dict(sorted(error_codes.items())),
        "categories": dict(sorted(categories.items())),
    }


class HTTPClient:
    def __init__(self, base_url, timeout):
        parsed = urlparse(base_url)
        if parsed.scheme not in ("http", "https") or not parsed.hostname:
            raise ValueError("base URL must be HTTP(S)")
        self.scheme = parsed.scheme
        self.host = parsed.hostname
        self.port = parsed.port or (443 if parsed.scheme == "https" else 80)
        self.timeout = timeout
        self.connection = None

    def connect(self):
        if self.scheme == "https":
            self.connection = http.client.HTTPSConnection(
                self.host,
                self.port,
                timeout=self.timeout,
                context=ssl.create_default_context(),
            )
        else:
            self.connection = http.client.HTTPConnection(
                self.host,
                self.port,
                timeout=self.timeout,
            )

    def get(self, path):
        for attempt in range(2):
            try:
                if self.connection is None:
                    self.connect()
                self.connection.request(
                    "GET",
                    path,
                    headers={
                        "Connection": "keep-alive",
                        "User-Agent": "kjs-load-drill/1",
                    },
                )
                response = self.connection.getresponse()
                body = response.read()
                return response.status, body, None
            except (OSError, http.client.HTTPException) as error:
                if self.connection is not None:
                    self.connection.close()
                    self.connection = None
                if attempt == 1:
                    return 0, b"", f"transport:{type(error).__name__}"
        raise AssertionError("unreachable")

    def close(self):
        if self.connection is not None:
            self.connection.close()
            self.connection = None


def request_json(client, path):
    status, body, transport_error = client.get(path)
    if transport_error:
        raise RuntimeError(transport_error)
    if status != 200:
        raise RuntimeError(f"unexpected status {status} for {path}")
    payload = json.loads(body)
    return payload


class Workload:
    def __init__(self, base_url, timeout):
        self.client = HTTPClient(base_url, timeout)
        self.lock = threading.Lock()
        self.snapshot = ""
        self.snapshot_changes = []
        self.buildings = []
        self.campus_id = ""
        self.date = datetime.now(ZoneInfo("Asia/Shanghai")).date().isoformat()
        self.day_blocks = []

    def initialize(self):
        context = request_json(self.client, "/api/v1/context")
        data = context.get("data", {})
        snapshot = context.get("meta", {}).get("snapshot_id", "")
        if not data.get("has_data") or not snapshot:
            raise RuntimeError("load drill needs one published snapshot")
        self.set_snapshot(snapshot, record=False)
        catalog = request_json(
            self.client,
            "/api/v1/catalog?" + urlencode({"snapshot_id": snapshot}),
        )
        catalog_data = catalog.get("data", {})
        buildings = catalog_data.get("buildings", [])
        blocks = catalog_data.get("blocks", [])
        if not buildings or not blocks:
            raise RuntimeError("catalog is empty")
        weekday = datetime.fromisoformat(self.date).isoweekday()
        day_blocks = sorted(
            (block for block in blocks if block.get("weekday") == weekday),
            key=lambda block: (block.get("start_time", ""), block.get("code", "")),
        )
        if len(day_blocks) < 2:
            raise RuntimeError("weekday catalog needs at least two blocks")
        with self.lock:
            self.buildings = buildings
            self.campus_id = buildings[0]["campus_id"]
            self.day_blocks = day_blocks

    def set_snapshot(self, snapshot, record=True):
        if not snapshot:
            return
        with self.lock:
            if snapshot == self.snapshot:
                return
            previous = self.snapshot
            self.snapshot = snapshot
            if record:
                self.snapshot_changes.append(
                    {
                        "observed_at": datetime.now(ZoneInfo("Asia/Shanghai")).isoformat(),
                        "from": previous,
                        "to": snapshot,
                    }
                )

    def request_path(self, endpoint, number):
        with self.lock:
            snapshot = self.snapshot
            buildings = self.buildings
            campus_id = self.campus_id
            blocks = list(self.day_blocks)
        building = buildings[number % len(buildings)]
        building_id = building["building_id"]
        block = blocks[number % len(blocks)]["code"]

        if endpoint == "context":
            return "/api/v1/context", None
        if endpoint == "catalog":
            return "/api/v1/catalog?" + urlencode({"snapshot_id": snapshot}), snapshot
        if endpoint == "available":
            variant = number % 4
            params = {
                "snapshot_id": snapshot,
                "date": self.date,
                "start_block": blocks[0]["code"],
                "end_block": blocks[1]["code"],
                "page": 1 + (number % 3),
                "page_size": 20,
            }
            if variant in (0, 1):
                params["building_id"] = building_id
                params["end_block"] = blocks[0]["code"]
            else:
                params["campus_id"] = campus_id
            if variant == 3:
                params["q"] = "001"
            return "/api/v1/rooms/available?" + urlencode(params), snapshot
        if endpoint == "day":
            room = f"R{(number * 37) % 100 + 1:03d}"
            params = {
                "snapshot_id": snapshot,
                "date": self.date,
                "building_id": building_id,
                "upstream_room_id": room,
            }
            return "/api/v1/rooms/day?" + urlencode(params), snapshot
        if endpoint == "details":
            occupied = number % 2 == 0
            room = "R100" if occupied else "R099"
            details_block = blocks[0 if occupied else 1]["code"]
            params = {
                "snapshot_id": snapshot,
                "date": self.date,
                "building_id": building_id,
                "upstream_room_id": room,
                "block": details_block,
            }
            return "/api/v1/rooms/details?" + urlencode(params), snapshot
        if endpoint == "screen":
            params = {
                "snapshot_id": snapshot,
                "date": self.date,
                "block": block,
            }
            if number % 4 == 0:
                params["campus_id"] = campus_id
            return "/api/v1/screen?" + urlencode(params), snapshot
        raise AssertionError("unknown endpoint")


class Collector:
    def __init__(self, workload):
        self.workload = workload
        self.lock = threading.Lock()
        self.samples = []
        self.workers = set()

    def record(
        self,
        worker,
        endpoint,
        path,
        requested,
        sent_at,
        started_epoch,
        status,
        body,
        transport_error,
    ):
        elapsed_ms = (time.monotonic() - sent_at) * 1000
        error_code = ""
        meta_snapshot = ""
        category = "ok"
        if transport_error:
            error_code = transport_error
            category = "unexpected"
        else:
            try:
                payload = json.loads(body)
            except (ValueError, UnicodeDecodeError):
                payload = None
            if isinstance(payload, dict):
                meta_snapshot = str(payload.get("meta", {}).get("snapshot_id", ""))
                error = payload.get("error")
                if isinstance(error, dict):
                    error_code = str(error.get("code", ""))
            if status == 429:
                error_code = error_code or "rate_limited"
                category = "rate_limited"
            elif status < 200 or status >= 300:
                if 400 <= status < 500 and error_code in BUSINESS_CODES:
                    category = "business_4xx"
                else:
                    category = "unexpected"
            elif not isinstance(payload, dict):
                error_code = "invalid_json"
                category = "unexpected"
            elif endpoint == "context":
                if not meta_snapshot or not payload.get("data", {}).get("has_data"):
                    error_code = "missing_snapshot"
                    category = "unexpected"
                else:
                    self.workload.set_snapshot(meta_snapshot)
            elif meta_snapshot != requested:
                error_code = "snapshot_mismatch"
                category = "unexpected"

        sample = {
            "worker": worker,
            "endpoint": endpoint,
            "path": path,
            "requested_snapshot": requested or "",
            "served_snapshot": meta_snapshot or requested or "",
            "started_epoch": started_epoch,
            "elapsed_ms": elapsed_ms,
            "status": status,
            "error_code": error_code,
            "category": category,
        }
        with self.lock:
            self.samples.append(sample)
            self.workers.add(worker)


class UserWorker(threading.Thread):
    def __init__(self, worker_id, work_queue, base_url, timeout, collector):
        super().__init__(daemon=True)
        self.worker_id = worker_id
        self.work_queue = work_queue
        self.client = HTTPClient(base_url, timeout)
        self.collector = collector

    def run(self):
        while True:
            task = self.work_queue.get()
            if task is None:
                break
            endpoint, path, requested, sent_at, started_epoch = task
            status, body, transport_error = self.client.get(path)
            self.collector.record(
                self.worker_id,
                endpoint,
                path,
                requested,
                sent_at,
                started_epoch,
                status,
                body,
                transport_error,
            )
        self.client.close()


def build_report(args, workload, collector, started, finished, planned):
    samples = collector.samples
    endpoints = collections.defaultdict(list)
    by_snapshot = collections.defaultdict(lambda: collections.defaultdict(list))
    for sample in samples:
        endpoints[sample["endpoint"]].append(sample)
        if sample["served_snapshot"]:
            by_snapshot[sample["served_snapshot"]][sample["endpoint"]].append(sample)

    endpoint_summary = {
        name: summarize(items) for name, items in sorted(endpoints.items())
    }
    snapshot_summary = {
        snapshot: {
            name: summarize(items) for name, items in sorted(groups.items())
        }
        for snapshot, groups in sorted(by_snapshot.items())
    }
    first_requests = {}
    for sample in samples:
        first_requests.setdefault(sample["endpoint"], round(sample["elapsed_ms"], 3))

    categories = collections.Counter(item["category"] for item in samples)
    per_second = []
    if samples:
        first_epoch = min(item["started_epoch"] for item in samples)
        buckets = collections.defaultdict(list)
        for sample in samples:
            buckets[int(sample["started_epoch"] - first_epoch)].append(sample)
        for second in sorted(buckets):
            items = buckets[second]
            per_second.append(
                {
                    "second": second,
                    "count": len(items),
                    "p95_ms": percentile(
                        [item["elapsed_ms"] for item in items], 0.95
                    ),
                    "rate_limited": sum(
                        item["category"] == "rate_limited" for item in items
                    ),
                    "business_4xx": sum(
                        item["category"] == "business_4xx" for item in items
                    ),
                    "unexpected": sum(
                        item["category"] == "unexpected" for item in items
                    ),
                }
            )
    non_screen = [
        sample for sample in samples if sample["endpoint"] != "screen"
    ]
    screen = endpoints.get("screen", [])
    overall = summarize(samples)
    unexpected_rate = (
        categories.get("unexpected", 0) / len(samples) if samples else 1.0
    )
    non_screen_p95 = percentile(
        [item["elapsed_ms"] for item in non_screen], 0.95
    )
    screen_p95 = percentile([item["elapsed_ms"] for item in screen], 0.95)
    targets = {
        "non_screen_p95_le_500ms": non_screen_p95 <= 500,
        "screen_p95_le_1000ms": screen_p95 <= 1000,
        "unexpected_rate_lt_1pct": unexpected_rate < 0.01,
        "rate_limited_is_zero": categories.get("rate_limited", 0) == 0,
    }
    elapsed = max(finished - started, 0.001)
    return {
        "config": {
            "base_url": args.base_url,
            "duration_seconds": args.duration,
            "requested_rps": args.rps,
            "simulated_users": args.users,
            "date": workload.date,
            "timeout_seconds": args.timeout,
        },
        "started_at": args.started_at,
        "finished_at": datetime.now(ZoneInfo("Asia/Shanghai")).isoformat(),
        "elapsed_seconds": round(elapsed, 3),
        "planned_requests": planned,
        "issued_requests": len(samples),
        "observed_rps": round(len(samples) / elapsed, 3),
        "workers_with_requests": len(collector.workers),
        "snapshot_changes": workload.snapshot_changes,
        "first_request_ms_by_endpoint": first_requests,
        "overall": overall,
        "non_screen_p95_ms": non_screen_p95,
        "screen_p95_ms": screen_p95,
        "unexpected_error_rate": round(unexpected_rate, 6),
        "categories": dict(sorted(categories.items())),
        "per_second": per_second,
        "endpoints": endpoint_summary,
        "by_snapshot": snapshot_summary,
        "slowest_requests": [
            {
                "endpoint": item["endpoint"],
                "path": item["path"],
                "elapsed_ms": round(item["elapsed_ms"], 3),
                "status": item["status"],
                "error_code": item["error_code"],
            }
            for item in sorted(
                samples, key=lambda sample: sample["elapsed_ms"], reverse=True
            )[:20]
        ],
        "targets": targets,
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--base-url", required=True)
    parser.add_argument("--duration", type=float, default=300)
    parser.add_argument("--rps", type=float, default=20)
    parser.add_argument("--users", type=int, default=100)
    parser.add_argument("--timeout", type=float, default=10)
    parser.add_argument("--output", required=True)
    parser.add_argument("--require-switch", action="store_true")
    args = parser.parse_args()
    if args.duration <= 0 or args.rps <= 0 or args.users < 1:
        parser.error("duration, rps and users must be positive")

    workload = Workload(args.base_url, args.timeout)
    workload.initialize()
    args.started_at = datetime.now(ZoneInfo("Asia/Shanghai")).isoformat()
    collector = Collector(workload)
    work_queues = [queue.Queue(maxsize=4) for _ in range(args.users)]
    workers = [
        UserWorker(
            index,
            work_queues[index],
            args.base_url,
            args.timeout,
            collector,
        )
        for index in range(args.users)
    ]
    for worker in workers:
        worker.start()

    planned = int(args.duration * args.rps)
    started = time.monotonic()
    first_slot = started + 1.0
    for number in range(planned):
        target = first_slot + number / args.rps
        wait = target - time.monotonic()
        if wait > 0:
            time.sleep(wait)
        endpoint = choose_endpoint(number)
        path, requested = workload.request_path(endpoint, number)
        sent_at = time.monotonic()
        work_queues[number % args.users].put(
            (endpoint, path, requested, sent_at, time.time())
        )
    for work_queue in work_queues:
        work_queue.put(None)
    for worker in workers:
        worker.join()
    finished = time.monotonic()
    workload.client.close()

    report = build_report(args, workload, collector, first_slot, finished, planned)
    output = Path(args.output)
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text(
        json.dumps(report, ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
    )
    print(
        json.dumps(
            {
                "issued_requests": report["issued_requests"],
                "observed_rps": report["observed_rps"],
                "snapshots_seen": len(report["by_snapshot"]),
                "snapshot_changes": len(report["snapshot_changes"]),
                "non_screen_p95_ms": report["non_screen_p95_ms"],
                "screen_p95_ms": report["screen_p95_ms"],
                "unexpected_error_rate": report["unexpected_error_rate"],
                "categories": report["categories"],
                "targets": report["targets"],
            },
            ensure_ascii=False,
        )
    )
    failed = not all(report["targets"].values())
    if args.require_switch and len(report["by_snapshot"]) < 2:
        failed = True
    raise SystemExit(1 if failed else 0)


if __name__ == "__main__":
    main()
