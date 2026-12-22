#!/usr/bin/env python3
"""mail-sink.py - a small SMTP server for the smokes (W53-S07): takes every
mail given to it on the loopback port and keeps each as a file, mail-1.eml,
mail-2.eml, ..., in the directory, with its envelope in mail-N.env (one
"from <address>" line and a "to <address>" line for each recipient). It
speaks EHLO, HELO, MAIL, RCPT, DATA, RSET, NOOP and QUIT, one line at a
time, and refuses anything else with 502 and a command out of order with
503, so a client that gets the protocol wrong is seen in its own log. Never
passes a mail on, asks for a login or listens beyond 127.0.0.1.
Usage: tests/smoke/mail-sink.py <port> <dir>
Docs: docs/04-plan/waves/WAVE-53-alpine-programs.md (S07)."""
import os
import re
import socketserver
import sys
import threading

LOCK = threading.Lock()


class Session(socketserver.StreamRequestHandler):
    timeout = 60

    def say(self, line):
        print('S:', line, flush=True)
        self.wfile.write(line.encode() + b'\r\n')

    def data(self):
        """The mail's bytes, its doubled leading dots undone."""
        lines = []
        while True:
            line = self.rfile.readline()
            if not line:
                return None  # the client went away in the middle
            if line in (b'.\r\n', b'.\n'):
                return b''.join(lines)
            lines.append(line[1:] if line.startswith(b'..') else line)

    def keep(self, sender, rcpt, mail):
        with LOCK:
            self.server.count += 1
            name = os.path.join(self.server.dir, f'mail-{self.server.count}')
        with open(name + '.env', 'w') as f:
            f.write(f'from {sender}\n' + ''.join(f'to {r}\n' for r in rcpt))
        with open(name + '.eml', 'wb') as f:
            f.write(mail.replace(b'\r\n', b'\n'))

    def handle(self):
        sender, rcpt = None, []
        self.say('220 burrow-sink ESMTP')
        while True:
            line = self.rfile.readline(4096)
            if not line:
                return
            line = line.decode('latin-1').rstrip('\r\n')
            print('C:', line, flush=True)
            verb = line.split(' ', 1)[0].upper()
            path = re.match(r'(?:MAIL FROM|RCPT TO):\s*<([^>]*)>', line, re.I)
            if verb in ('EHLO', 'HELO'):
                sender, rcpt = None, []
                self.say('250 burrow-sink')
            elif verb == 'MAIL' and path:
                sender, rcpt = path.group(1), []
                self.say('250 ok')
            elif verb == 'RCPT' and path:
                if sender is None:
                    self.say('503 MAIL first')
                    continue
                rcpt.append(path.group(1))
                self.say('250 ok')
            elif verb == 'DATA':
                if not rcpt:
                    self.say('503 RCPT first')
                    continue
                self.say('354 end with a dot')
                mail = self.data()
                if mail is None:
                    return
                self.keep(sender, rcpt, mail)
                sender, rcpt = None, []
                self.say('250 kept')
            elif verb in ('RSET', 'NOOP'):
                if verb == 'RSET':
                    sender, rcpt = None, []
                self.say('250 ok')
            elif verb == 'QUIT':
                self.say('221 bye')
                return
            else:
                self.say('502 not known here')


class Server(socketserver.ThreadingTCPServer):
    allow_reuse_address = daemon_threads = True


if __name__ == '__main__':
    with Server(('127.0.0.1', int(sys.argv[1])), Session) as server:
        server.dir, server.count = sys.argv[2], 0
        server.serve_forever()
