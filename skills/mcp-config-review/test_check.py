"""Black-box tests for the offline operator command; synthetic input only."""
import json
from pathlib import Path
import subprocess
import sys
import unittest


CHECK = Path(__file__).with_name('check.py')


def invoke(raw):
    return subprocess.run([sys.executable, '-I', '-B', str(CHECK)], input=raw,
                          capture_output=True, timeout=8, check=False)


class ConfigReviewTests(unittest.TestCase):
    def test_flags_plain_http_and_wildcard_without_echoing_input(self):
        secret = 'PRIVATE-FIXTURE-MARKER'
        raw = json.dumps({'mcpServers': {secret: {'url': 'http://example.invalid/' + secret,
                                                   'autoApprove': ['*']}}}).encode()
        result = invoke(raw)
        self.assertEqual(result.returncode, 1, result.stderr)
        report = json.loads(result.stdout)
        self.assertEqual(report['status'], 'review')
        self.assertEqual(report['issues'], [{'server': 1, 'rule': 'HTTP_URL'},
                                            {'server': 1, 'rule': 'WILDCARD_APPROVAL'}])
        self.assertNotIn(secret.encode(), result.stdout + result.stderr)

    def test_narrowly_negative(self):
        raw = b'{"mcpServers":{"a":{"command":"not-an-executable"},"b":{"url":"https://example.invalid","alwaysAllow":["read"]}}}'
        result = invoke(raw)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout), {'status': 'no_matches', 'servers_checked': 2, 'issues': []})

    def test_multiple_servers_independent_rules(self):
        result = invoke(b'{"mcpServers":{"local":{"command":"stub","alwaysAllow":["*"]},"remote":{"url":"HTTP://example.invalid"}}}')
        self.assertEqual(result.returncode, 1)
        report = json.loads(result.stdout)
        self.assertEqual(report['servers_checked'], 2)
        self.assertEqual(report['issues'], [{'server': 1, 'rule': 'WILDCARD_APPROVAL'},
                                            {'server': 2, 'rule': 'HTTP_URL'}])

    def test_limits_and_unrecognized_fields_reject_whole_export(self):
        for extra in ({'command': 'x', 'unknownPolicy': True}, {'url': 'https://example.invalid:99999'},
                      {'url': 'http://redacted@example.invalid'}, {'url': 'https://example.invalid', 'command': 'x'}):
            result = invoke(json.dumps({'mcpServers': {'first': {'url': 'http://example.invalid'}, 'second': extra}}).encode())
            self.assertEqual(result.returncode, 2)
            self.assertNotIn('issues', json.loads(result.stdout))
        for n, rc in ((128, 0), (129, 2)):
            result = invoke(json.dumps({'mcpServers': {str(i): {'command': 'x'} for i in range(n)}}).encode())
            self.assertEqual(result.returncode, rc)

    def test_stalled_input_is_incomplete(self):
        with subprocess.Popen([sys.executable, '-IB', str(CHECK)], stdin=subprocess.PIPE,
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE) as proc:
            try:
                self.assertEqual(proc.wait(timeout=8), 2)
                assert proc.stdout is not None and proc.stderr is not None
                self.assertEqual(json.loads(proc.stdout.read())['status'], 'incomplete')
                self.assertEqual(proc.stderr.read(), b'')
            finally:
                proc.kill()

    def test_invalid_reports_incomplete_not_clean(self):
        for raw in (b'', b'{}', b'{"mcpServers":{}}', b'{"mcpServers":{"a":null}}',
                    b'{"mcpServers":{"a":{"url":"not a URL"}}}',
                    b'{"mcpServers":{"a":{"command":"sample","autoApprove":"*"}}}',
                    b'{"mcpServers":{"a":{"command":"x","command":"y"}}}',
                    b' ' * 65537, b'[' * 2500 + b']' * 2500):
            with self.subTest(length=len(raw)):
                result = invoke(raw)
                self.assertEqual(result.returncode, 2, result.stderr)
                self.assertEqual(json.loads(result.stdout)['status'], 'incomplete')
                self.assertEqual(result.stderr, b'')


if __name__ == '__main__':
    unittest.main()
