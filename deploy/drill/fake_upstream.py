#!/usr/bin/env python3
"""Synthetic school and OCR service for isolated container drills."""

import json
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlparse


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

    def do_GET(self):
        parsed = urlparse(self.path)
        query = parse_qs(parsed.query)
        if parsed.path == "/":
            self.send_body(
                200,
                '<form id="loginForm"></form>',
                headers={"Set-Cookie": "JSESSIONID=synthetic; Path=/"},
            )
        elif parsed.path == "/verifycode.servlet":
            self.send_body(200, b"\xff\xd8\xff", "image/jpeg")
        elif parsed.path == "/Logon.do":
            body = "pool#00000000000000000000" if query.get("method") == ["logon"] else ""
            self.send_body(200, body, "text/plain; charset=utf-8")
        elif parsed.path == "/jsxsd/framework/jsMain.jsp":
            self.send_body(
                200,
                '教学一体化服务平台<iframe id="Frame0" src="/jsxsd/framework/jsMain_new.jsp?t1=1"></iframe>',
            )
        elif parsed.path == "/jsxsd/framework/jsMain_new.jsp":
            self.send_body(404, "not found")
        elif parsed.path == "/jsxsd/kbxx/jsjy_query":
            self.send_body(
                200,
                '<input id="xnxqh" value="2026-2027-1">'
                '<select id="kbjcmsid"><option value="mode">默认</option></select>'
                '<select id="xqbh"><option value="1">曲阜</option><option value="2">其他</option></select>',
            )
        elif parsed.path == "/jsxsd/kbxx/jsjy_processAjax":
            if query.get("xqid") == ["1"]:
                self.send_body(200, '[{"dm":"B1","dmmc":"格物楼"}]')
            elif query.get("xqid") == ["2"]:
                self.send_body(200, '[{"dm":"B2","dmmc":"另一栋楼"}]')
            else:
                self.send_body(400, "missing campus", "text/plain; charset=utf-8")
        elif parsed.path == "/jsxsd/kbxx/initJc":
            self.send_body(200, '{"success":true,"mtdjs":2}', "application/json")
        elif parsed.path == "/jsxsd/kbxx/jsjy_jszyqk":
            time.sleep(1.2)
            self.send_body(
                200,
                '<table id="tab1"><tr><td>教室占用情况</td></tr></table>'
                '<form id="Form1"><table><tr><td><table>'
                "<tr><td>教室状态：</td><td></td><td>正常上课</td></tr>"
                "<tr><td>教室：</td><td></td><td>教学楼102</td></tr>"
                "<tr><td>课程：</td><td></td><td>Synthetic Course</td></tr>"
                "<tr><td>周次：</td><td></td><td>1</td></tr>"
                "<tr><td>任课教师：</td><td></td><td>Synthetic Teacher</td></tr>"
                "</table></td></tr></table></form>",
            )
        else:
            self.send_body(404, "unexpected upstream operation", "text/plain; charset=utf-8")

    def do_POST(self):
        parsed = urlparse(self.path)
        query = parse_qs(parsed.query)
        length = int(self.headers.get("Content-Length", "0"))
        if length:
            self.rfile.read(length)
        if parsed.path == "/ocr":
            self.send_body(
                200,
                json.dumps({"code": 200, "data": "1234"}),
                "application/json",
            )
        elif parsed.path == "/jsxsd/framework/main_index_loadkb.jsp":
            self.send_body(
                200,
                '<script>$("#li_showWeek").html('
                '"<span class=\\"main_text\\">第1周</span>/1周");</script>',
            )
        elif parsed.path == "/jsxsd/kbxx/jsjy_query2":
            header = (
                '<input name="startZc" value="1"><input name="endZc" value="1">'
                '<input name="startJc" value=""><input name="endJc" value="">'
                '<input name="startXq" value="1"><input name="endXq" value="7">'
                '<table id="dataListHeader"><tr><td>wrong</td></tr></table>'
                "<table id=\"dataList\"><tr><td>教室</td>"
            )
            cells = '<td tdvalue="0102" tdKssj="08:00" tdJssj="09:30">01<br>02</td>' * 7
            room1 = '<tr jsbh="R1"><td>教学楼101(90/0)</td>' + "<td></td>" * 7 + "</tr>"
            room2 = '<tr jsbh="R2"><td>教学楼102(90/0)</td><td>◆</td>' + "<td></td>" * 6 + "</tr>"
            self.send_body(200, header + cells + room1 + room2 + "</table>")
        elif parsed.path == "/Logon.do":
            body = "pool#00000000000000000000" if query.get("method") == ["logon"] else ""
            self.send_body(200, body, "text/plain; charset=utf-8")
        else:
            self.send_body(404, "unexpected upstream operation", "text/plain; charset=utf-8")

    def log_message(self, fmt, *args):
        return


if __name__ == "__main__":
    ThreadingHTTPServer(("0.0.0.0", 9000), Handler).serve_forever()
