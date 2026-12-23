#!/usr/bin/env python3
"""Synthetic school and OCR service for the isolated load drill."""

import json
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlparse


BUILDING_COUNT = 20
ROOMS_PER_BUILDING = 100
TOTAL_WEEKS = 20
BLOCKS = (
    ("0102", "01<br>02", "08:00", "09:40"),
    ("0304", "03<br>04", "10:00", "11:40"),
    ("0506", "05<br>06", "14:00", "15:40"),
    ("0708", "07<br>08", "16:00", "17:40"),
    ("0910", "09<br>10", "19:00", "20:40"),
)

state_lock = threading.Lock()
state = {
    "matrix_delay_ms": 0,
    "details_delay_ms": 0,
    "session_expired": False,
    "bad_matrix": False,
    "details_fail": False,
}
stats = {}
matrix_cache = {}


def bump(name):
    with state_lock:
        stats[name] = stats.get(name, 0) + 1


def snapshot_state():
    with state_lock:
        return dict(state), dict(stats)


def cell_mark(room, week, weekday, slot):
    if week == 1 and slot == 1 and room == 100:
        return "◆"
    if week == 1 and slot == 2 and room == 99:
        return "◆Ｊ"
    if (room * 11 + week * 17 + weekday * 7 + slot * 13) % 997 == 0:
        return "?"
    return ""


def matrix_body(building, week):
    key = (building, week)
    with state_lock:
        cached = matrix_cache.get(key)
    if cached is not None:
        return cached

    building_number = int(building[1:])
    building_name = f"基准楼{building_number:03d}"
    header = "<tr><td>教室</td>"
    for _weekday in range(1, 8):
        for code, sections, start, end in BLOCKS:
            header += (
                f'<td tdvalue="{code}" tdkssj="{start}" tdjssj="{end}">'
                f"{sections}</td>"
            )
    header += "</tr>"

    rows = []
    for room in range(1, ROOMS_PER_BUILDING + 1):
        row = [f'<tr jsbh="R{room:03d}"><td>{building_name}教室{room:03d}</td>']
        for weekday in range(1, 8):
            for slot in range(1, len(BLOCKS) + 1):
                row.append(f"<td>{cell_mark(room, week, weekday, slot)}</td>")
        row.append("</tr>")
        rows.append("".join(row))

    body = (
        f'<input name="startZc" value="{week}">'
        f'<input name="endZc" value="{week}">'
        '<input name="startJc" value="">'
        '<input name="endJc" value="">'
        '<input name="startXq" value="1">'
        '<input name="endXq" value="7">'
        '<table id="dataListHeader"><tr><td>ignored</td></tr></table>'
        '<table id="dataList">'
        f"{header}{''.join(rows)}</table>"
    )
    with state_lock:
        matrix_cache[key] = body
    return body


def details_body(room):
    room_number = int(room[1:])
    records = 2 if room_number % 20 == 0 else 1
    groups = []
    for index in range(records):
        suffix = "A" if index == 0 else "B"
        groups.append(
            "<table><tr>"
            "<td>教室状态：</td><td></td><td>正常上课</td>"
            "</tr><tr>"
            f"<td>教室：</td><td></td><td>{room}</td>"
            "</tr><tr>"
            f"<td>课程：</td><td></td><td>Synthetic Course {suffix}</td>"
            "</tr><tr>"
            "<td>周次：</td><td></td><td>1-20</td>"
            "</tr><tr>"
            "<td>任课教师：</td><td></td><td>Synthetic Teacher</td>"
            "</tr></table>"
        )
    return (
        '<table id="tab1"><tr><td>教室占用情况</td></tr></table>'
        '<form id="Form1"><table><tr><td>'
        f"{''.join(groups)}"
        "</td></tr></table></form>"
    )


def control_update(query):
    with state_lock:
        for name in ("matrix_delay_ms", "details_delay_ms"):
            if name in query:
                value = int(query[name][0])
                state[name] = max(0, min(value, 60000))
        for name in ("session_expired", "bad_matrix", "details_fail"):
            if name in query:
                state[name] = query[name][0].lower() in ("1", "true", "yes")
        return dict(state)


class Handler(BaseHTTPRequestHandler):
    def send_body(self, status, body, content_type="text/html; charset=utf-8", headers=None):
        data = body if isinstance(body, bytes) else body.encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(data)))
        for key, value in (headers or {}).items():
            self.send_header(key, value)
        self.end_headers()
        self.wfile.write(data)

    def send_expired(self):
        self.send_body(200, '<form id="loginForm"></form>')

    def delayed(self, state_name):
        with state_lock:
            delay = state[state_name] / 1000
        if delay:
            time.sleep(delay)

    def do_GET(self):
        parsed = urlparse(self.path)
        query = parse_qs(parsed.query)
        if parsed.path == "/__control":
            self.send_body(
                200,
                json.dumps(control_update(query)),
                "application/json",
            )
            return
        if parsed.path == "/__stats":
            _, counts = snapshot_state()
            self.send_body(200, json.dumps(counts), "application/json")
            return
        if parsed.path == "/":
            bump("login")
            self.send_body(
                200,
                '<form id="loginForm"></form>',
                headers={"Set-Cookie": "JSESSIONID=synthetic-load; Path=/"},
            )
        elif parsed.path == "/verifycode.servlet":
            bump("verifycode")
            self.send_body(200, b"\xff\xd8\xff", "image/jpeg")
        elif parsed.path == "/Logon.do":
            bump("logon_param")
            body = "pool#00000000000000000000" if query.get("method") == ["logon"] else ""
            self.send_body(200, body, "text/plain; charset=utf-8")
        elif parsed.path == "/jsxsd/framework/jsMain.jsp":
            bump("login_verify")
            self.send_body(
                200,
                '教学一体化服务平台<iframe id="Frame0" src="/jsxsd/framework/jsMain_new.jsp?t1=1"></iframe>',
            )
        elif parsed.path == "/jsxsd/framework/jsMain_new.jsp":
            bump("calendar")
            self.send_body(404, "not found")
        elif parsed.path == "/jsxsd/framework/main_index_loadkb.jsp":
            bump("calendar_fragment")
            with state_lock:
                expired = state["session_expired"]
            if expired:
                self.send_expired()
                return
            self.send_body(
                200,
                '<script>$("#li_showWeek").html('
                '"<span class=\\"main_text\\">第1周</span>/20周");</script>',
            )
        elif parsed.path == "/jsxsd/kbxx/jsjy_query":
            bump("term")
            with state_lock:
                expired = state["session_expired"]
            if expired:
                self.send_expired()
                return
            self.send_body(
                200,
                '<input id="xnxqh" value="2026-2027-1">'
                '<select id="kbjcmsid"><option value="mode">默认</option></select>'
                '<select id="xqbh"><option value="1">曲阜</option></select>',
            )
        elif parsed.path == "/jsxsd/kbxx/jsjy_processAjax":
            bump("buildings")
            with state_lock:
                expired = state["session_expired"]
            if expired:
                self.send_expired()
                return
            if query.get("xqid") != ["1"]:
                self.send_body(400, "missing campus", "text/plain; charset=utf-8")
                return
            buildings = [
                {"dm": f"B{number:03d}", "dmmc": f"基准楼{number:03d}"}
                for number in range(1, BUILDING_COUNT + 1)
            ]
            self.send_body(200, json.dumps(buildings), "application/json")
        elif parsed.path == "/jsxsd/kbxx/initJc":
            bump("sections")
            with state_lock:
                expired = state["session_expired"]
            if expired:
                self.send_expired()
                return
            self.send_body(200, '{"success":true,"mtdjs":10}', "application/json")
        elif parsed.path == "/jsxsd/kbxx/jsjy_jszyqk":
            bump("details")
            self.delayed("details_delay_ms")
            with state_lock:
                expired = state["session_expired"]
                fail = state["details_fail"]
            if expired:
                self.send_expired()
                return
            if fail:
                self.send_body(
                    200,
                    '<table id="tab1"><tr><td>教室占用情况</td></tr></table>'
                    "<table><tr><td>教室状态：</td><td></td><td>x</td></tr>"
                    "<tr><td>教室状态：</td><td></td><td>y</td></tr></table>",
                )
                return
            room = query.get("jsbh", ["R001"])[0]
            self.send_body(200, details_body(room))
        else:
            self.send_body(404, "unexpected upstream operation", "text/plain; charset=utf-8")

    def do_POST(self):
        parsed = urlparse(self.path)
        query = parse_qs(parsed.query)
        length = int(self.headers.get("Content-Length", "0"))
        raw_body = self.rfile.read(length).decode("utf-8") if length else ""
        body_params = parse_qs(raw_body)
        for key, values in body_params.items():
            query.setdefault(key, []).extend(values)
        if parsed.path == "/jsxsd/framework/main_index_loadkb.jsp":
            bump("calendar_fragment")
            with state_lock:
                expired = state["session_expired"]
            if expired:
                self.send_expired()
                return
            self.send_body(
                200,
                '<script>$("#li_showWeek").html('
                '"<span class=\\"main_text\\">第1周</span>/20周");</script>',
            )
        elif parsed.path == "/ocr":
            bump("ocr")
            self.send_body(
                200,
                json.dumps({"code": 200, "data": "1234"}),
                "application/json",
            )
        elif parsed.path == "/Logon.do":
            bump("logon")
            body = "pool#00000000000000000000" if query.get("method") == ["logon"] else ""
            self.send_body(200, body, "text/plain; charset=utf-8")
        elif parsed.path == "/jsxsd/kbxx/jsjy_query2":
            bump("matrix")
            self.delayed("matrix_delay_ms")
            with state_lock:
                expired = state["session_expired"]
                bad_matrix = state["bad_matrix"]
            if expired:
                self.send_expired()
                return
            if bad_matrix:
                self.send_body(200, "<div>malformed matrix</div>")
                return
            building = query.get("jxlbh", [""])[0]
            week_text = query.get("zc", ["0"])[0]
            if (
                not building.startswith("B")
                or not building[1:].isdigit()
                or not 1 <= int(building[1:]) <= BUILDING_COUNT
                or not week_text.isdigit()
                or not 1 <= int(week_text) <= TOTAL_WEEKS
            ):
                self.send_body(400, "invalid matrix request", "text/plain; charset=utf-8")
                return
            self.send_body(200, matrix_body(building, int(week_text)))
        else:
            self.send_body(404, "unexpected upstream operation", "text/plain; charset=utf-8")

    def log_message(self, _fmt, *_args):
        return


if __name__ == "__main__":
    ThreadingHTTPServer(("0.0.0.0", 9000), Handler).serve_forever()
