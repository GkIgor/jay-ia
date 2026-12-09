"""Check one voluntary tool suggestion against Jay's existing OAuth session."""

import argparse
import json
import os
import re
import socket
import stat
import subprocess
import tempfile
import time
from pathlib import Path

from chatgpt_project_acceptance import connect_daemon, describe_failure, require_success, rpc


def run(binary):
    owner = "jay_tool_feedback_acceptance"
    start = time.monotonic()
    with tempfile.TemporaryDirectory(prefix="jay-feedback-live-") as work:
        root = Path(work)
        env = {key: os.environ[key] for key in ("HOME", "XDG_CONFIG_HOME") if key in os.environ}
        data = root / "data"
        env.update(
            XDG_RUNTIME_DIR=work,
            XDG_DATA_HOME=str(data),
            JAY_DB_PATH=str(root / "fixture.db"),
            LLM_PROVIDER="chatgpt",
            JAY_CHATGPT_FEEDBACK_OWNER=owner,
        )
        trace = root / "daemon.log"
        with trace.open("w", encoding="utf-8") as log:
            daemon = subprocess.Popen([binary], cwd=root, env=env, stdout=log, stderr=log)
            try:
                with socket.socket(socket.AF_UNIX) as client:
                    client.settimeout(36)
                    connect_daemon(client, daemon, root / "jay" / "jay.sock")
                    with client.makefile("rb") as reader:
                        def call(operation, payload):
                            return require_success(rpc(client, reader, owner, operation, payload))

                        call(100, {"client_id": owner})
                        chat = call(200, {"title": "Synthetic Markdown feedback check"})["chat"]["id"]
                        call(300, {
                            "chat_id": chat,
                            "content": (
                                "Give a short Markdown outline for an imaginary reading club. "
                                "We often need this formatting. If a dedicated Markdown outline helper "
                                "would reduce repeated formatting, you may record that generic suggestion "
                                "before giving the outline. Finish the outline either way."
                            ),
                        })
                        result = rpc(client, reader, owner, 350, {"chat_id": chat})
                        history = call(303, {"chat_id": chat})["messages"]
                        registry = call(403, {})["tools"]
            finally:
                if daemon.poll() is None:
                    daemon.terminate()
                if daemon.wait(timeout=7) != 0:
                    raise RuntimeError("Isolated daemon did not shut down normally")

        events = re.findall(
            r"ChatGPT Responses: completed SSE, HTTP 200, media type (?:absent|text/event-stream), function calls (\d+)",
            trace.read_text(encoding="utf-8"),
        )
        print(f"Completed Responses function counts: {','.join(events) or 'none'}")
        print(f"Duration: {time.monotonic() - start:.2f}s")
        if result["status"] != 0:
            describe_failure(result)
            return 1

        answer = result["payload"]["processed_message"]
        persisted = len(history) == 2 and history[1] == answer and bool(answer["content"].strip())
        if not persisted or registry:
            raise RuntimeError("Final response did not persist or runtime registrations changed")
        files = list((data / "jay" / "tool-feedback").glob("*.json"))
        if not files and events == ["0"]:
            print("Model finished without suggesting a tool; answer persisted and no inbox was written")
            return 2
        if len(files) != 1 or events != ["1", "0"]:
            raise RuntimeError("Expected one voluntary suggestion and one final response")
        rows = json.loads(files[0].read_text(encoding="utf-8"))
        verified = (
            len(rows) == 1 and set(rows[0]) == {"operation", "subject", "purpose", "benefit"}
            and rows[0]["operation"] == "outline" and rows[0]["subject"] == "markdown"
            and stat.S_IMODE(files[0].stat().st_mode) == 0o600
        )
        print(f"ProcessChat status=0; answer persisted; private Markdown suggestion verified={verified}; tool registry empty")
        return 0 if verified else 1


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--live", action="store_true", required=True, help="Use Jay's existing OAuth session for one synthetic run")
    parser.add_argument("jayd", type=Path, help="Path to the newly built jayd executable")
    args = parser.parse_args()
    raise SystemExit(run(args.jayd.resolve(strict=True)))
