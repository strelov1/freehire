"""A stand-in for the model behind LLM_BASE_URL, for what onboarding asks of it: reading a
search phrase. It knows the words below and nothing else, so it needs no key and every run
reads a phrase the same way. `VERIFY_LLM=stub stack.sh up` starts it and points the API at it."""

import json
import re
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

WORDS = {
    "portugal": ("countries", "pt"),
    "germany": ("countries", "de"),
    "europe": ("regions", "eu"),
    "remote": ("work_mode", "remote"),
    "senior": ("seniority", "senior"),
    "go": ("skills", "go"),
}


class Model(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"llm-stub")

    def do_POST(self):
        request = json.loads(self.rfile.read(int(self.headers["content-length"])))
        phrase = json.dumps(request["messages"][-1]["content"]).lower()
        reading = {"summary": "stub"}
        for word in re.findall(r"[a-z]+", phrase):
            if word in WORDS:
                facet, value = WORDS[word]
                reading.setdefault(facet, []).append(value)
        message = {"role": "assistant", "content": json.dumps(reading)}
        answer = json.dumps(
            {
                "id": "stub",
                "object": "chat.completion",
                "created": 0,
                "model": request.get("model"),
                "choices": [{"index": 0, "message": message, "finish_reason": "stop"}],
                "usage": {
                    "prompt_tokens": 1,
                    "completion_tokens": 1,
                    "total_tokens": 2,
                },
            }
        ).encode()
        self.send_response(200)
        self.send_header("content-type", "application/json")
        self.send_header("content-length", str(len(answer)))
        self.end_headers()
        self.wfile.write(answer)


ThreadingHTTPServer(("127.0.0.1", int(sys.argv[1])), Model).serve_forever()
