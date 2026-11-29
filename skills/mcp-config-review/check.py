"""Operator-side check of a redacted MCP configuration projection, via stdin only."""
import json
import signal
import sys
from urllib.parse import urlsplit


MAX_BYTES = 65536
MAX_SERVERS = 128


def invalid(*_):
    raise ValueError


def unique_object(pairs):
    obj = dict(pairs)
    if len(obj) != len(pairs):
        invalid()
    return obj


def inspect(raw):
    if len(raw) > MAX_BYTES:
        invalid()
    config = json.loads(raw.decode('utf-8'), object_pairs_hook=unique_object,
                        parse_constant=invalid)
    if not isinstance(config, dict) or set(config) != {'mcpServers'}:
        invalid()
    servers = config['mcpServers']
    if not isinstance(servers, dict) or not 1 <= len(servers) <= MAX_SERVERS:
        invalid()
    issues = []
    for ordinal, (name, entry) in enumerate(servers.items(), 1):
        if not name.strip() or not isinstance(entry, dict):
            invalid()
        if entry.keys() - {'url', 'command', 'autoApprove', 'alwaysAllow'}:
            invalid()
        if ('url' in entry) == ('command' in entry):
            invalid()
        if 'command' in entry:
            if not isinstance(entry['command'], str) or not entry['command'].strip():
                invalid()
        else:
            url = entry['url']
            if not isinstance(url, str) or any(c.isspace() or ord(c) < 32 or c == '\\' for c in url):
                invalid()
            parsed = urlsplit(url)
            if (parsed.scheme not in {'http', 'https'} or not parsed.hostname
                    or parsed.username is not None or parsed.port == 0):
                invalid()
            if parsed.scheme == 'http':
                issues.append({'server': ordinal, 'rule': 'HTTP_URL'})
        wildcard = False
        for field in ('autoApprove', 'alwaysAllow'):
            values = entry.get(field, [])
            if not isinstance(values, list) or not all(isinstance(x, str) and x.strip() for x in values):
                invalid()
            wildcard |= '*' in values
        if wildcard:
            issues.append({'server': ordinal, 'rule': 'WILDCARD_APPROVAL'})
    return {'status': 'review' if issues else 'no_matches', 'servers_checked': len(servers), 'issues': issues}


def main():
    try:
        if len(sys.argv) != 1:
            invalid()
        signal.signal(signal.SIGALRM, invalid)
        signal.alarm(5)
        report = inspect(sys.stdin.buffer.read(MAX_BYTES + 1))
    except (ValueError, OSError, RecursionError):
        report = {'status': 'incomplete', 'reason': 'invalid, unsupported, oversized or timed-out input'}
    finally:
        signal.alarm(0)
    print(json.dumps(report, separators=(',', ':')))
    return {'no_matches': 0, 'review': 1, 'incomplete': 2}[report['status']]


if __name__ == '__main__':
    sys.exit(main())
