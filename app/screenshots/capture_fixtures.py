#!/usr/bin/env python3
"""Captures the API responses the screenshots use, from the real backend.

Runs the Go server locally with mock KRA on a scratch database, registers the
demo business, issues its invoices and writes the responses to fixtures.json.
Fixtures that are written by hand (items, API keys, webhook) are kept.

    cd app/screenshots && python3 capture_fixtures.py   # needs Go and Postgres
    cd .. && flutter test screenshots --update-goldens
"""
import json
import os
import secrets
import subprocess
import sys
import time
import urllib.error
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
BACKEND = os.path.join(HERE, '..', '..', 'backend')
DB = 'revpay_shots'
PG = os.environ.get('PG_URL', 'postgres://postgres@localhost:5432')
PORT = 8099
BASE = f'http://127.0.0.1:{PORT}/api/mobile'
KEEP = ['/items/', '/api-keys/', '/webhook/', 'POST /api-keys/']


def call(method, path, token=None, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header('Content-Type', 'application/json')
    if token:
        req.add_header('Authorization', 'Bearer ' + token)
    try:
        with urllib.request.urlopen(req) as r:
            return json.load(r)
    except urllib.error.HTTPError as e:
        sys.exit(f'{method} {path}: {e.code} {e.read().decode()}')


def main():
    fixtures_path = os.path.join(HERE, 'fixtures.json')
    old = json.load(open(fixtures_path))
    subprocess.run(['psql', PG + '/postgres', '-qc', f'DROP DATABASE IF EXISTS {DB}', '-c', f'CREATE DATABASE {DB}'], check=True)
    env = dict(os.environ, DATABASE_URL=f'{PG}/{DB}?sslmode=disable', ADDR=f':{PORT}', KRA_USE_MOCK='true',
               SECRET_KEY=secrets.token_hex(32), ENCRYPTION_KEY='IcBAMfaCjiVrVuGCZ07aC4bRN0Rb0Nu1dBUz9mEL6uI=')
    binary = os.path.join(os.environ.get('TMPDIR', '/tmp'), 'revpay-shots-server')
    subprocess.run(['go', 'build', '-o', binary, './cmd/server'], cwd=BACKEND, check=True)
    server = subprocess.Popen([binary], cwd=BACKEND, env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        for _ in range(120):
            try:
                urllib.request.urlopen(f'http://127.0.0.1:{PORT}/health')
                break
            except OSError:
                time.sleep(0.5)
        else:
            sys.exit('server did not start')
        out = capture()
    finally:
        server.terminate()
        server.wait()
        subprocess.run(['psql', PG + '/postgres', '-qc', f'DROP DATABASE IF EXISTS {DB}'])
    for k in KEEP:
        if k in old:
            out[k] = old[k]
    json.dump(out, open(fixtures_path, 'w'), indent=1, ensure_ascii=False)
    print('wrote', fixtures_path, 'with', len(out), 'responses')


def capture():
    password = 'Shots-' + secrets.token_urlsafe(12)
    r = call('POST', '/auth/register-business/', body={
        'full_name': 'Jane Wanjiru', 'email': 'demo@revpay.test', 'password': password,
        'company_name': 'Mama Mboga Supplies Ltd', 'tin': 'P051234567X', 'contact_phone': '0712345678',
        'business_address': 'Moi Avenue, Eldoret', 'business_type': 'Retail',
        'device_serial_number': 'RVP-OSCU-0001', 'device_type': 'oscu'})
    token = r['data']['tokens']['access'] if 'tokens' in r['data'] else r['data']['access']
    subprocess.run(['psql', f'{PG}/{DB}', '-qc', "UPDATE revpay_companies SET status='active'"], check=True)

    def invoice(customer, pay, items, **extra):
        body = {'payment_type': pay, 'items': [
            {'item_name': n, 'item_code': c, 'quantity': q, 'unit_price': p, 'tax_type': t} for n, c, q, p, t in items]}
        if customer:
            body['customer_name'] = customer
        body.update(extra)
        return call('POST', '/invoices/', token, body)['data']

    invoice('Eldoret Fresh Grocers', 'CASH', [('Maize 90kg bag', 'MAIZE90', 4, '4200', 'A')])
    invoice('Chebet Cafe', 'CARD', [('Milk 500ml', 'MLK500', 48, '65', 'B'), ('Bread 400g', 'BRD400', 20, '70', 'B')])
    invoice('Kipchoge Hardware', 'MOBILE', [('Nails 1kg', 'NAIL1', 5, '220', 'B'), ('Cement 50kg', 'CEM50', 10, '850', 'B')])
    invoice('Wanjiku Farm', 'MOBILE', [('Maize 90kg bag', 'MAIZE90', 10, '3200', 'A')],
            transaction_type='purchase', customer_tin='A123456789Z', supplier_invoice_no='17')
    sale = invoice('', 'MOBILE', [('Sugar 2kg', 'SUG2', 3, '340', 'B')])

    out = {}
    for path in ['/auth/me/', '/dashboard/stats/', '/invoices/', '/notifications/list/', '/reports/summary/',
                 '/devices/', '/company/profile/', '/reports/x/', '/reports/plu/']:
        out[path] = call('GET', path, token)
    out['/invoices/ID/'] = call('GET', f'/invoices/{sale["id"]}/', token)
    out['/invoices/ID/receipt/'] = call('GET', f'/invoices/{sale["id"]}/receipt/', token)
    z = call('POST', '/reports/z/', token)['data']
    out['/reports/z/'] = call('GET', '/reports/z/', token)
    out['/reports/z/ID/'] = call('GET', f'/reports/z/{z["report"]["id"]}/', token)
    return out


if __name__ == '__main__':
    main()
