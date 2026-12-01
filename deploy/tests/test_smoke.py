"""DineQueue smoke checks, network mocked and no cloud credentials."""
import contextlib
import importlib.util
import io
import json
from pathlib import Path
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('smoke', Path(__file__).parents[1] / 'smoke_test.py')
smoke = importlib.util.module_from_spec(spec)
spec.loader.exec_module(smoke)


class SmokeTests(unittest.TestCase):
    def responses(self, path, data=None, csrf=None):
        return {
            '/api/health/live': (200,b'{"status":"ok"}'),
            '/api/health/ready': (200,b'{"status":"ready"}'),
            '/login': (200,b'<html>Sign in</html>'),
            '/api/v1/auth/me': (401,b'{"error":{"code":"UNAUTHENTICATED"}}'),
            '/api/v1/host/queues': (401,b'{"error":{"code":"UNAUTHENTICATED","message":"Please sign in.","requestId":"r"}}'),
            '/api/v1/public/displays/smoke-check-display-off/now-serving': (404,b'{"error":{"code":"NOT_FOUND","message":"Display not found.","requestId":"r"}}'),
        }[path]

    ANON = len(smoke.ANONYMOUS_CHECKS)

    def test_read_only_public_checks_and_anonymous_authorization(self):
        with patch.object(smoke, 'Client') as client, contextlib.redirect_stdout(io.StringIO()):
            client.return_value.request.side_effect=self.responses
            smoke.check('https://dinequeue.example.test', {})
            self.assertEqual(client.return_value.request.call_count,self.ANON)

    def test_db_not_ready_fails(self):
        def unavailable(path, **kwargs):
            return (503,b'{"status":"unavailable"}') if path=='/api/health/ready' else self.responses(path)
        with patch.object(smoke, 'Client') as client, patch.object(smoke.time,'sleep'), contextlib.redirect_stdout(io.StringIO()):
            client.return_value.request.side_effect=unavailable
            with self.assertRaisesRegex(RuntimeError,'/api/health/ready'):
                smoke.check('https://dinequeue.example.test',{})

    def test_public_display_must_be_default_off_and_host_routes_need_login(self):
        leaks = {
            '/api/v1/public/displays/smoke-check-display-off/now-serving': [
                (200,b'{"tickets":[{"ticketCode":"A-001","status":"CALLED"}]}'),
                (404,b'{"error":{"code":"NOT_FOUND"},"tickets":[]}'),
                (404,b'{"error":{"code":"VALIDATION_ERROR"}}'),
                (404,b'<html>{"tickets":[{"ticketCode":"A-001"}]}</html>'),
            ],
            '/api/v1/host/queues': [(200,b'{"queues":[]}'), (401,b'{"error":{"code":"UNAUTHENTICATED"},"queues":[]}')],
        }
        for path, bad_responses in leaks.items():
            for bad in bad_responses:
                with self.subTest(path=path, response=bad), patch.object(smoke,'Client') as client, patch.object(smoke.time,'sleep'), contextlib.redirect_stdout(io.StringIO()):
                    client.return_value.request.side_effect=lambda p,data=None,csrf=None,bad=bad,path=path: bad if p==path else self.responses(p)
                    with self.assertRaisesRegex(RuntimeError,'Smoke check failed: '+path):
                        smoke.check('https://example.test',{})

    def test_new_checks_also_hold_for_a_rollback_image_without_the_public_route(self):
        # An older web image has no rewrite for the public path, so Next.js answers with
        # its own HTML 404 page (observed against a real local build for an unknown path).
        def older(path,data=None,csrf=None):
            if path.startswith('/api/v1/public/'): return 404,b'<!DOCTYPE html><html lang="en"><head><title>404: This page could not be found.</title></head></html>'
            return self.responses(path)
        with patch.object(smoke,'Client') as client, contextlib.redirect_stdout(io.StringIO()):
            client.return_value.request.side_effect=older
            smoke.check('https://example.test',{})

    def test_rejects_insecure_or_credentialed_origin_before_network(self):
        for origin in ('http://example.test','https://user:secret@example.test','https://example.test/path','https://example.test?query=1'):
            with self.assertRaises(ValueError): smoke.check(origin,{})

    def test_partial_credentials_are_rejected_before_network(self):
        with patch.object(smoke,'Client',side_effect=AssertionError('network client created')):
            with self.assertRaises(ValueError): smoke.check('https://example.test',{'SMOKE_EMAIL':'test@example.test'})

    def test_logout_even_after_authenticated_identity_failure(self):
        def response(path,data=None,csrf=None):
            if path=='/api/v1/auth/login': return 200,b'{"csrfToken":"test-csrf","user":{"role":"HOST"}}'
            if path=='/api/v1/auth/logout': return 204,b''
            if path=='/api/v1/auth/me' and client.return_value.request.call_count>self.ANON: return 500,b'{}'
            return self.responses(path,data,csrf)
        with patch.object(smoke,'Client') as client, contextlib.redirect_stdout(io.StringIO()):
            client.return_value.request.side_effect=response
            client.return_value.secure_session.return_value=True
            with self.assertRaisesRegex(RuntimeError,'Authenticated'):
                smoke.check('https://example.test',{'SMOKE_EMAIL':'test@example.test','SMOKE_PASSWORD':'not-a-real-password'})
            self.assertEqual(client.return_value.request.call_args.args[0],'/api/v1/auth/logout')

    def test_missing_secure_cookie_is_rejected_and_session_revoked(self):
        def response(path,data=None,csrf=None):
            if path=='/api/v1/auth/login': return 200,b'{"csrfToken":"test-csrf","user":{"role":"CUSTOMER"}}'
            if path=='/api/v1/auth/logout': return 204,b''
            return self.responses(path,data,csrf)
        with patch.object(smoke,'Client') as client, contextlib.redirect_stdout(io.StringIO()):
            client.return_value.request.side_effect=response
            client.return_value.secure_session.return_value=False
            with self.assertRaisesRegex(RuntimeError,'Secure'):
                smoke.check('https://example.test',{'SMOKE_EMAIL':'test@example.test','SMOKE_PASSWORD':'not-a-real-password'})
            self.assertEqual(client.return_value.request.call_args.args[0],'/api/v1/auth/logout')

    def test_malformed_identity_payloads_fail_cleanly_and_logout(self):
        payloads = [b'{"user":null}', b'[]', b'null', b'"unexpected"',
                    b'{"user":[]}', b'{"user":"unexpected"}', b'{}',
                    b'{"user":{"role":"ADMIN"}}', b'not-json']
        for payload in payloads:
            with self.subTest(payload=payload), patch.object(smoke,'Client') as client, contextlib.redirect_stdout(io.StringIO()) as output:
                def response(path,data=None,csrf=None):
                    if path=='/api/v1/auth/login':
                        return 200,b'{"csrfToken":"test-csrf","user":{"role":"HOST"}}'
                    if path=='/api/v1/auth/logout': return 204,b''
                    if path=='/api/v1/auth/me' and client.return_value.request.call_count>self.ANON:
                        return 200,payload
                    return self.responses(path,data,csrf)
                client.return_value.request.side_effect=response
                client.return_value.secure_session.return_value=True
                with self.assertRaisesRegex(RuntimeError,'^Authenticated identity smoke failed$'):
                    smoke.check('https://example.test',{'SMOKE_EMAIL':'test@example.test','SMOKE_PASSWORD':'not-a-real-password'})
                self.assertEqual(client.return_value.request.call_args.args[0],'/api/v1/auth/logout')
                self.assertEqual(client.return_value.request.call_args.kwargs,{'data':{},'csrf':'test-csrf'})
                self.assertEqual(sum(call.args[0]=='/api/v1/auth/logout' for call in client.return_value.request.call_args_list),1)
                self.assertNotIn('PASS secure login and authenticated identity',output.getvalue())

    def test_supported_identity_roles_pass_and_logout(self):
        for role in ('CUSTOMER','HOST'):
            with self.subTest(role=role), patch.object(smoke,'Client') as client, contextlib.redirect_stdout(io.StringIO()) as output:
                def response(path,data=None,csrf=None):
                    if path=='/api/v1/auth/login':
                        return 200,b'{"csrfToken":"test-csrf"}'
                    if path=='/api/v1/auth/logout': return 204,b''
                    if path=='/api/v1/auth/me' and client.return_value.request.call_count>self.ANON:
                        return 200,json.dumps({'user':{'role':role}}).encode()
                    return self.responses(path,data,csrf)
                client.return_value.request.side_effect=response
                client.return_value.secure_session.return_value=True
                smoke.check('https://example.test',{'SMOKE_EMAIL':'test@example.test','SMOKE_PASSWORD':'not-a-real-password'})
                self.assertIn('PASS secure login and authenticated identity',output.getvalue())
                self.assertEqual(client.return_value.request.call_args.args[0],'/api/v1/auth/logout')


if __name__=='__main__': unittest.main()
