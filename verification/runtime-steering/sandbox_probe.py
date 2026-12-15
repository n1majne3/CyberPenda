"""Run the image's provider bridge against a gated, container-local Responses stream."""
import itertools
import json
import os
from pathlib import Path
import subprocess
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


root = Path('/probe')
requests = itertools.count(1 + max((int(p.stem) for p in root.glob('[0-9]*.json')), default=0))


class Responses(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def send_event(self, name, response):
        data = json.dumps({'type': name, 'response': response})
        self.wfile.write(f'event: {name}\ndata: {data}\n\n'.encode())
        self.wfile.flush()

    def do_POST(self):
        if self.path != '/v1/responses':
            self.send_error(404)
            return
        body = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        sequence = next(requests)
        self.send_response(200)
        self.send_header('Content-Type', 'text/event-stream')
        self.end_headers()
        response = {'id': f'resp_{sequence}', 'status': 'in_progress'}
        self.send_event('response.created', response)
        inputs = [item for item in body['input'] if item.get('role') == 'user']
        receipt = {'model': body['model'], 'last': inputs[-1]['content'] if inputs else []}
        tmp = root / f'{sequence}.tmp'
        tmp.write_text(json.dumps(receipt))
        tmp.replace(root / f'{sequence}.json')
        while not (root / f'release-{sequence}').exists():
            time.sleep(0.05)
        response.update(status='completed', output=[], usage={'input_tokens': 1, 'output_tokens': 1, 'total_tokens': 2})
        self.send_event('response.completed', response)


with ThreadingHTTPServer(('127.0.0.1', 0), Responses) as server:
    threading.Thread(target=server.serve_forever, daemon=True).start()
    config = 'model_providers.control_probe={name="Probe",base_url="http://127.0.0.1:%d/v1",wire_api="responses",requires_openai_auth=false}' % server.server_port
    command = sys.argv[1:] + ['-c', config, '-c', 'model_provider="control_probe"']
    child = subprocess.Popen(command, stdout=subprocess.PIPE)
    for raw in child.stdout:
        frame = json.loads(raw)
        if frame.get('id') == 'lost-ack' and 'result' in frame:
            (root / 'accepted-before-exit').write_text(frame['result']['turnId'])
            os._exit(42)
        sys.stdout.buffer.write(raw)
        sys.stdout.buffer.flush()
    sys.exit(child.wait())
