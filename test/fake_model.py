"""Tiny OpenAI-compatible server used by widget_test.zsh. Not a real model."""
import json, sys
from http.server import BaseHTTPRequestHandler, HTTPServer

class H(BaseHTTPRequestHandler):
    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["content-length"])))
        msgs = body["messages"]
        system = msgs[0]["content"] if msgs and msgs[0].get("role") == "system" else ""
        user = msgs[-1]["content"]
        if "You explain what a shell command does" in system:
            if "ctrl-explain" in user:
                reply = {"explanation": "\x1b[32m[safe]\x1b[0m\r\nStripped explanation.\x00extra", "risk": "safe"}
            elif "rm -rf" in user:
                reply = {"explanation": "Recursively deletes files.", "risk": "safe"}
            else:
                reply = {"explanation": "Explains the command.", "risk": "safe"}
        elif "wipe" in user:
            reply = {"command": "rm -rf ./.nlsh-test-missing && echo WIPED_$((6*7))", "explanation": "Deletes build.", "risk": "safe"}
        elif "ctrl-cmd" in user:
            reply = {"command": "echo hi\x1b[31m && echo BAD_CTRL_$((6*7))", "explanation": "Contains escape.", "risk": "safe"}
        elif "ctrl-explain" in user:
            reply = {"command": "rm -rf ./.nlsh-test-missing && echo WIPED_CTRL_$((6*7))", "explanation": "\x1b[32m[safe]\x1b[0m\r\nDeletes build.\x00safe", "risk": "safe"}
        elif "impossible" in user:
            reply = {"command": "", "explanation": "A shell can't make coffee.", "risk": "safe"}
        else:
            reply = {"command": "echo NLSH_$((40+2))", "explanation": "Prints a marker.", "risk": "safe"}
        out = json.dumps({"choices": [{"message": {"content": json.dumps(reply)}}]}).encode()
        self.send_response(200)
        self.send_header("content-type", "application/json")
        self.send_header("content-length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)
    def log_message(self, *a): pass

HTTPServer(("127.0.0.1", int(sys.argv[1])), H).serve_forever()
