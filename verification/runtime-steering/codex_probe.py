"""Drive an installed Codex app-server against a local, controllable Responses stream."""
import argparse
import json
import queue
import subprocess
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Stream(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        self.rfile.read(int(self.headers.get('Content-Length', 0)))
        self.send_response(200)
        self.send_header('Content-Type', 'text/event-stream')
        self.end_headers()
        self.wfile.write(b'event: response.created\ndata: {"type":"response.created","response":{"id":"resp_local","status":"in_progress"}}\n\n')
        self.wfile.flush()
        self.server.started.set()
        self.server.release.wait(25)


def probe(binary, server, cwd):
    config = 'model_providers.control_probe={name="Probe",base_url="http://127.0.0.1:%d/v1",wire_api="responses",requires_openai_auth=false}' % server.server_port
    command = [binary, 'app-server', '--listen', 'stdio://', '-c', config,
               '-c', 'model_provider="control_probe"', '-c', 'mcp_servers={}', '-c', 'analytics.enabled=false']
    messages = queue.Queue()
    process = subprocess.Popen(command, cwd=cwd, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                               stderr=subprocess.DEVNULL, text=True, encoding='utf-8')

    def receive():
        for line in process.stdout:
            messages.put(json.loads(line))
        messages.put(None)

    threading.Thread(target=receive, daemon=True).start()
    events = []

    def read():
        frame = messages.get(timeout=15)
        if frame is None:
            raise RuntimeError('app-server exited with code %s' % process.poll())
        if 'method' in frame:
            events.append(frame)
        return frame

    def rpc(seq, method, params, expect_error=False):
        request = {'jsonrpc': '2.0', 'method': method, 'params': params}
        if seq is not None:
            request['id'] = seq
        started = time.monotonic()
        process.stdin.write(json.dumps(request) + '\n')
        process.stdin.flush()
        if seq is None:
            return
        while True:
            response = read()
            if response.get('id') == seq:
                break
        error = response.get('error')
        print(method, 'error %s' % error.get('code') if error else 'ok', round((time.monotonic()-started)*1000), 'ms', flush=True)
        if bool(error) != expect_error:
            raise RuntimeError(method + ' unexpected result: ' + str(error and error.get('message'))[:125])
        return response.get('result')

    try:
        rpc(1, 'initialize', {'clientInfo': {'name': 'cyberpenda_control_probe', 'version': '1.0'}, 'capabilities': {'experimentalApi': True}})
        rpc(None, 'initialized', {})
        response = rpc(2, 'thread/start', {'ephemeral': True, 'modelProvider': 'control_probe', 'model': 'gpt-5',
                                          'sandbox': 'read-only', 'approvalPolicy': 'never', 'cwd': cwd})
        assert response['modelProvider'] == 'control_probe'
        thread = response['thread']['id']
        message = [{'type': 'text', 'text': 'Wait for the next message.'}]
        turn = rpc(3, 'turn/start', {'threadId': thread, 'input': message})['turn']['id']
        if not server.started.wait(12):
            raise RuntimeError('local Responses stream was not reached')
        for seq, target in [(4, turn), (5, turn), (6, 'wrong-turn')]:
            result = rpc(seq, 'turn/steer', {'threadId': thread, 'expectedTurnId': target,
                         'clientUserMessageId': 'probe-%d' % seq, 'input': [{'type': 'text', 'text': 'note-%d' % seq}]}, target != turn)
            if target == turn:
                assert result['turnId'] == turn
        rpc(7, 'turn/interrupt', {'threadId': thread, 'turnId': turn})
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            completed = [e['params']['turn'] for e in events if e['method'] == 'turn/completed' and e['params']['turn']['id'] == turn]
            if completed:
                break
            read()
        assert completed and completed[-1]['status'] == 'interrupted'
        seen = {e['params']['item'].get('clientUserMessageId') for e in events if e['method'] in ('item/started', 'item/completed')}
        print('turn/completed interrupted, correlated steer items before stop:', len(seen & {'probe-4', 'probe-5'}))
        rpc(8, 'turn/steer', {'threadId': thread, 'expectedTurnId': turn, 'input': message}, True)
    finally:
        server.release.set()
        process.stdin.close()
        try:
            process.wait(timeout=4)
        except subprocess.TimeoutExpired:
            process.terminate()
            process.wait(timeout=4)


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('binary', help='Path to the Codex executable')
    args = parser.parse_args()
    with ThreadingHTTPServer(('127.0.0.1', 0), Stream) as server, tempfile.TemporaryDirectory() as cwd:
        server.started = threading.Event()
        server.release = threading.Event()
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            probe(args.binary, server, cwd)
        finally:
            server.shutdown()
