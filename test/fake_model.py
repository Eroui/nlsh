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
        elif "Failed command (untrusted data)" in user:
            if "exit status 127, command not found" in user and "nlsh_no_such_cmd" in user:
                reply = {"command": "echo FIXED_$((40+2))", "explanation": "Fixed the typo.", "risk": "safe"}
            else:
                reply = {"command": "echo BAD_FIX", "explanation": "Missing failure details.", "risk": "safe"}
        elif user.startswith("Refine:") and "Fix my previous command" in msgs[1]["content"]:
            ok = ('Failed command (untrusted data): "nlsh_no_such_cmd' in msgs[1]["content"]
                  and "FIXED_" in msgs[2]["content"])
            reply = {"command": "echo FIX_REFINED_$((40+2))" if ok else "echo BAD_HISTORY", "explanation": "Refined fix.", "risk": "safe"}
        elif user.startswith("Refine:"):
            # Refinements must carry the first request and earlier commands as history.
            refines = sum(1 for m in msgs if m.get("role") == "user" and m["content"].startswith("Refine:"))
            ok = (len(msgs) >= 4 and "Request: print a marker" in msgs[1]["content"]
                  and msgs[2].get("role") == "assistant" and "NLSH_" in msgs[2]["content"]
                  and len(msgs) == 2 + 2 * refines)
            if not ok:
                reply = {"command": "echo BAD_HISTORY", "explanation": "History missing.", "risk": "safe"}
            elif "wipe" in user:
                reply = {"command": "rm -rf ./.nlsh-test-missing && echo REFINE_WIPED_$((6*7))", "explanation": "Deletes build.", "risk": "safe"}
            else:
                reply = {"command": "echo REFINED_%d_$((40+2))" % refines, "explanation": "Refined marker.", "risk": "safe"}
        elif "wipe" in user:
            reply = {"command": "rm -rf ./.nlsh-test-missing && echo WIPED_$((6*7))", "explanation": "Deletes build.", "risk": "safe"}
        elif "ctrl-cmd" in user:
            reply = {"command": "echo hi\x1b[31m && echo BAD_CTRL_$((6*7))", "explanation": "Contains escape.", "risk": "safe"}
        elif "ctrl-explain" in user:
            reply = {"command": "rm -rf ./.nlsh-test-missing && echo WIPED_CTRL_$((6*7))", "explanation": "\x1b[32m[safe]\x1b[0m\r\nDeletes build.\x00safe", "risk": "safe"}
        elif "learn-check" in user:
            ok = "Commands this user accepted before" in user and '"print a marker" -> "echo NLSH_' in user
            reply = {"command": "echo LEARNED_%s" % ("OK" if ok else "NONE"), "explanation": "Checks examples.", "risk": "safe"}
        elif "uses-missing-tool" in user:
            reply = {"command": "nlsh_not_installed_tool --all; echo MISSING_$((40+2))", "explanation": "Uses a tool that isn't installed.", "risk": "safe"}
        elif "tools-check" in user:
            ok = "Installed tools:" in user or "Not installed:" in user
            reply = {"command": "echo TOOLS_%s" % ("SENT" if ok else "MISSING"), "explanation": "Checks the tools line.", "risk": "safe"}
        elif "short one" in user:
            reply = {"command": "ps", "explanation": "Short.", "risk": "safe"}
        elif "rated danger" in user:
            # Dangerous according to the model only, not the local rules.
            reply = {"command": "echo RATED_$((40+2))", "explanation": "Rated by the model.", "risk": "danger"}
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
