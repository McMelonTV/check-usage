"""Fake internet: every provider host on 127.0.0.1:443. Replies come from ROUTES, set per scenario."""

import http.server, ssl, threading, json, time


class Fake:
    def __init__(self, cert='srv'):
        self.routes, self.log, self.lock = {}, [], threading.Lock()
        fake = self

        class H(http.server.BaseHTTPRequestHandler):
            protocol_version = 'HTTP/1.1'

            def log_message(self, *a):
                pass

            def go(self):
                n = int(self.headers.get('Content-Length') or 0)
                body = self.rfile.read(n).decode('utf8', 'replace') if n else ''
                host = self.headers.get('Host', '')
                path = self.path.split('?')[0]
                with fake.lock:
                    fake.log.append(
                        dict(
                            m=self.command,
                            u=host + self.path,
                            b=body,
                            h={k.lower(): v for k, v in self.headers.items() if k.lower() in KEEP},
                        )
                    )
                    r = (
                        fake.routes.get(f'{self.command} {host}{path}')
                        or fake.routes.get('*')
                        or (404, {'message': 'no such route'})
                    )
                    if isinstance(r, list):
                        r = r.pop(0) if len(r) > 1 else r[0]
                if callable(r):
                    r = r(self, body)
                status, data, *hd = r
                hd = dict(hd[0]) if hd else {}
                if hd.pop('SLEEP', None):
                    time.sleep(3)
                raw = (
                    data
                    if isinstance(data, bytes)
                    else data.encode()
                    if isinstance(data, str)
                    else json.dumps(data).encode()
                )
                try:
                    self.send_response(status)
                    for k, v in hd.items():
                        self.send_header(k, v)
                    if 'Content-Type' not in hd:
                        self.send_header('Content-Type', 'application/json')
                    self.send_header('Content-Length', str(len(raw)))
                    self.end_headers()
                    self.wfile.write(raw)
                except OSError:
                    pass

            do_GET = do_POST = do_HEAD = do_PUT = go

        class T(http.server.ThreadingHTTPServer):
            daemon_threads = True
            request_queue_size = 64

            def handle_error(self, *a):
                pass

        self.srv = T(('127.0.0.1', 443), H)
        c = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        c.load_cert_chain(f'/ca/{cert}.pem', f'/ca/{"self" if cert == "self" else "srv"}.key')
        self.srv.socket = c.wrap_socket(self.srv.socket, server_side=True, do_handshake_on_connect=False)
        threading.Thread(target=self.srv.serve_forever, daemon=True).start()

    def set(self, routes):
        self.routes, self.log = {k: list(v) if isinstance(v, list) else v for k, v in routes.items()}, []

    def stop(self):
        self.srv.shutdown()
        self.srv.server_close()


KEEP = {
    'authorization',
    'user-agent',
    'accept',
    'content-type',
    'chatgpt-account-id',
    'openai-beta',
    'originator',
    'anthropic-beta',
    'connect-protocol-version',
    'x-cursor-client-type',
    'x-codeium-csrf-token',
}
