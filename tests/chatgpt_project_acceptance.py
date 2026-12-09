"""Run one synthetic project-fixture ProcessChat with Jay's existing OAuth session."""

import argparse
import hashlib
import json
import os
import re
import socket
import subprocess
import tempfile
import time
import uuid
from pathlib import Path


def rpc(client, reader, owner, operation, payload):
    request = {
        "protocol_version": 1,
        "request_id": str(uuid.uuid4()),
        "client_id": owner,
        "type": operation,
        "payload": payload,
    }
    client.sendall(json.dumps(request).encode() + b"\n")
    response = json.loads(reader.readline())
    if response["request_id"] != request["request_id"] or response["type"] != operation:
        raise RuntimeError("IPC response did not match its request")
    return response


def require_success(response):
    if response["status"] != 0:
        raise RuntimeError(f"Synthetic IPC setup failed with status {response['status']}")
    return response["payload"]


def connect_daemon(client, daemon, endpoint):
    for _ in range(160):
        if daemon.poll() is not None:
            raise RuntimeError("Isolated daemon stopped before IPC startup")
        try:
            client.connect(str(endpoint))
            return
        except (FileNotFoundError, ConnectionRefusedError):
            time.sleep(0.025)
    raise RuntimeError("Isolated daemon did not publish its socket")


def describe_failure(response):
    message = response.get("error", {}).get("message", "")
    patterns = [
        r"ChatGPT Responses returned HTTP \d{3}(?: \([a-z0-9_]+\))?",
        r"ChatGPT Responses (?:transport failed|stream ended with [a-z._]+)",
        r"ChatGPT (?:sign-in required|plan use is disabled|fixture context exceeded 256 KiB)",
        r"ChatGPT returned (?:an unexpected function call|invalid fixture arguments)",
        r"read-only fixture stopped: [a-zA-Z0-9 ,]+:",
        r"context deadline exceeded",
    ]
    safe = next((match.group() for pattern in patterns if (match := re.search(pattern, message))), "details withheld")
    print(f"ProcessChat status={response['status']}; {safe}")


def run(binary):
    owner = "jay_project_fixture_acceptance"
    start = time.monotonic()
    with tempfile.TemporaryDirectory(prefix="jay-project-live-") as work:
        root = Path(work)
        env = {name: os.environ[name] for name in ("HOME", "XDG_CONFIG_HOME") if name in os.environ}
        env.update(
            XDG_RUNTIME_DIR=work,
            JAY_DB_PATH=str(root / "fixture.db"),
            LLM_PROVIDER="chatgpt",
            JAY_CHATGPT_FIXTURE_OWNER=owner,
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
                        chat = call(200, {"title": "Synthetic project fixture"})["chat"]["id"]
                        for tool_id, name in (
                            ("jay-native-fixture-find-project", "jay_fixture.find_project"),
                            ("jay-native-fixture-read-pending-item", "jay_fixture.read_pending_item"),
                        ):
                            call(400, {"id": tool_id, "name": name})
                        call(300, {
                            "chat_id": chat,
                            "content": "Find the pending item of project aurora using the available read-only tools. Return its exact value.",
                        })
                        result = rpc(client, reader, owner, 350, {"chat_id": chat})
                        history = call(303, {"chat_id": chat})["messages"]
            finally:
                if daemon.poll() is None:
                    daemon.terminate()
                if daemon.wait(timeout=7) != 0:
                    raise RuntimeError("Isolated daemon did not shut down normally")

        events, digests = [], []
        for line in trace.read_text(encoding="utf-8").splitlines():
            if match := re.search(r"ChatGPT Responses: completed SSE, HTTP 200, media type (absent|text/event-stream), function calls (\d+)", line):
                events.append(f"SSE {match[1]} calls={match[2]}")
            elif line.endswith("ChatGPT fixture: authorized native project lookup completed"):
                events.append("native lookup")
            elif match := re.search(r"ChatGPT fixture: authorized native pending item read completed, item_sha256=([0-9a-f]{64})$", line):
                events.append("native pending read")
                digests.append(match[1])
        print(" → ".join(events) if events else "No completed model or native fixture events")
        print(f"Duration: {time.monotonic() - start:.2f}s")
        if result["status"] != 0:
            describe_failure(result)
            print(f"Persisted messages: {len(history)}")
            return 1

        message = result["payload"]["processed_message"]
        marker = next(iter(re.findall(r"(?<![a-z0-9-])pending-[a-f0-9]{32}(?![a-f0-9])", message["content"])), "")
        verified = (
            len(history) == 2 and history[1] == message and message["sequence_no"] == 2
            and len(digests) == 1 and bool(marker) and hashlib.sha256(marker.encode()).hexdigest() == digests[0]
            and len(events) == 5 and events[1] == "native lookup" and events[3] == "native pending read"
            and events[0].endswith("calls=1") and events[2].endswith("calls=1") and events[4].endswith("calls=0")
        )
        print(f"ProcessChat status=0; dependent reads, persisted reply and pending-item digest verified={verified}")
        return 0 if verified else 1


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--live", action="store_true", required=True, help="Use Jay's existing OAuth session for one synthetic run")
    parser.add_argument("jayd", type=Path, help="Path to the newly built jayd executable")
    args = parser.parse_args()
    raise SystemExit(run(args.jayd.resolve(strict=True)))
