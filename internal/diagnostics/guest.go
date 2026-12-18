package diagnostics

import (
	"encoding/json"
	"strings"
)

// GuestRunner uses the same redaction expressions as the host, before journald
// receives service output. stdin and systemd notify sockets remain inherited.
func GuestRunner() string {
	rules := make([][2]string, 0, len(patterns))
	for _, p := range patterns {
		rules = append(rules, [2]string{p.re.String(), strings.ReplaceAll(p.replacement, "${1}", `\g<1>`)})
	}
	b, _ := json.Marshal(rules)
	return "#!/usr/bin/python3\n" + `import json, os, re, signal, subprocess, sys
rules = [(re.compile(pattern), replacement) for pattern, replacement in json.loads(` + string(mustJSON(string(b))) + `)]
child = subprocess.Popen(sys.argv[1:], stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
stopped_signal = 0
def stop(sig, _frame):
    global stopped_signal
    stopped_signal = sig
    try:
        child.send_signal(sig)
    except ProcessLookupError:
        pass
for sig in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP):
    signal.signal(sig, stop)
def key_state(data, active):
    begin, end = data.rfind(b'-----BEGIN '), data.rfind(b'-----END ')
    if begin < 0 and end < 0:
        return active
    return begin > end
private_key = False
while True:
    data = child.stdout.readline(24577)
    if not data:
        break
    if len(data) > 24576:
        overlap = b''
        while data:
            chunk = overlap + data
            private_key = key_state(chunk, private_key)
            if data.endswith(b'\n'):
                break
            overlap = chunk[-(len(b'-----BEGIN ') - 1):]
            data = child.stdout.readline(24577)
        print('[oversized output line omitted]', flush=True)
        continue
    if private_key or b'-----BEGIN ' in data:
        private_key = key_state(data, private_key)
        continue
    line = data.decode('utf-8', 'replace')
    for pattern, replacement in rules:
        line = pattern.sub(lambda match: match.expand(replacement), line)
    print(line.rstrip(), flush=True)
code = child.wait()
if stopped_signal and code in (-stopped_signal, 128 + stopped_signal):
    code = 0
sys.exit(code if code >= 0 else 128-code)
`
}
func mustJSON(v string) []byte { b, _ := json.Marshal(v); return b }
