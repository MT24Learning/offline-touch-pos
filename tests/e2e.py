"""End-to-end test of the till against the real companion program (development build).

Builds the companion for this machine, runs it in a temporary folder with TOUCHPOS_NO_WINDOW=1,
then drives the page with Playwright: sales, choice and free prices, menu editing, photos,
ticket deletion, day closing with its PDF report, settings, backups and quitting.

    pip install playwright && python -m playwright install chromium
    python tests/e2e.py            # add --shots to save screenshots in docs/screenshots/
"""
import json, os, pathlib, shutil, subprocess, sys, tempfile, time, urllib.request
from playwright.sync_api import sync_playwright

ROOT = pathlib.Path(__file__).resolve().parent.parent
SHOTS = ROOT / 'docs' / 'screenshots' if '--shots' in sys.argv else None
TMP = pathlib.Path(tempfile.mkdtemp(prefix='touchpos-'))
APP, DESK, USB = TMP / 'Touch POS', TMP / 'Desktop', pathlib.Path('/tmp/usbstick')
DATA = APP / 'Data'
URL = 'http://127.0.0.1:8024/'

APP.mkdir(parents=True); DESK.mkdir(); USB.mkdir(exist_ok=True)
shutil.copytree(ROOT / 'app', APP / 'app'); shutil.copytree(ROOT / 'seed', APP / 'Seed')
subprocess.run(['go', 'build', '-o', str(APP / 'touchpos'), '.'], cwd=ROOT / 'companion', check=True)
env = dict(os.environ, TOUCHPOS_NO_WINDOW='1', TOUCHPOS_DESKTOP=str(DESK))
proc = subprocess.Popen([str(APP / 'touchpos')], env=env)
for _ in range(50):
    try: urllib.request.urlopen(URL + 'api/ping'); break
    except Exception: time.sleep(0.1)

errors = []
def j(name): return json.loads((DATA / f'{name}.json').read_text(encoding='utf-8'))
def tap(page, sel, **kw): page.locator(sel, **kw).first.click()
def key(page, digits):
    for d in digits: page.locator(f'.pad button[data-k="{d}"]').click()
def shot(page, name):
    if not SHOTS: return
    style = page.add_style_tag(content='.toast{visibility:hidden}')  # passing messages stay out of the pictures
    page.screenshot(path=str(SHOTS / name))
    style.evaluate('el => el.remove()')

try:
    with sync_playwright() as p:
        b = p.chromium.launch(); pg = b.new_page(viewport={'width': 1024, 'height': 768})
        pg.on('console', lambda m: errors.append(m.text) if m.type == 'error' and '404' not in m.text else None)
        pg.on('pageerror', lambda e: errors.append(str(e)))
        pg.goto(URL); pg.wait_for_selector('.top'); pg.wait_for_timeout(500)
        assert 'Café' in pg.locator('.brand').inner_text(), 'shop name not shown'
        shot(pg, '01-sale.png')

        # sale 1: a quick item plus a free amount typed on the keypad
        tap(pg, '.qt', has_text='Café noir'); tap(pg, '.qt', has_text='Café noir'); key(pg, '15')
        shot(pg, '02-ticket.png')
        tap(pg, '.pay'); pg.wait_for_selector('text=Ticket imprimé'); shot(pg, '03-paid.png')
        svc = j('service'); assert svc['open'] and svc['number'] == 1 and svc['tickets'][0]['total'] == 35, svc
        raw = next(DATA.glob('last-print-*.bin')).read_bytes()
        assert b'Caf' in raw and b'TOTAL' in raw and raw.endswith(b'\x1dVB\x00'), raw[-20:]
        print('sale 1 ok', svc['tickets'][0])
        tap(pg, 'button[data-a="next"]')

        # sale 2: a choice price and a free-price item
        tap(pg, '.ct', has_text='Pâtisseries'); pg.wait_for_timeout(100)
        tap(pg, '.pt', has_text='Part de gâteau'); shot(pg, '04-choice.png'); tap(pg, 'button[data-a="choose"][data-v="15"]')
        tap(pg, 'button[data-a="closeCat"]'); tap(pg, '.ct', has_text='Suppléments')
        tap(pg, '.pt', has_text='Supplément'); key(pg, '4'); tap(pg, 'button[data-a="addAmount"]')
        tap(pg, '.pay'); pg.wait_for_selector('text=Ticket imprimé')
        t2 = j('service')['tickets'][1]
        assert t2['total'] == 19 and [i['name'] for i in t2['items']] == ['Part de gâteau', 'Supplément'], t2
        print('sale 2 ok', t2); tap(pg, 'button[data-a="next"]'); tap(pg, 'button[data-a="closeCat"]')

        # change a price
        tap(pg, 'button[data-a="toggleEdit"]'); tap(pg, '.qt', has_text='Café noir'); key(pg, '11'); shot(pg, '05-edit.png')
        tap(pg, 'button[data-a="savePrice"]')
        cn = [i for c in j('menu')['categories'] for i in c['items'] if i['name'] == 'Café noir'][0]
        assert cn['price'] == 11, cn; print('price ok')

        # new category with a photo, a product in it, then delete both
        tap(pg, 'button[data-a="newCat"]')
        for ch in 'SALADES': tap(pg, f'.kb button[data-k="{ch}"]')
        pg.locator('input[data-file="newPhoto"]').set_input_files(str(ROOT / 'tests' / 'assets' / 'salade.png')); pg.wait_for_timeout(500)
        shot(pg, '06-new-category.png'); tap(pg, 'button[data-a="newYes"]'); pg.wait_for_timeout(500)
        nc = j('menu')['categories'][-1]
        assert nc['name'] == 'Salades' and nc['image'] and (DATA / 'images' / nc['image']).exists(), nc
        tap(pg, 'button[data-a="newItem"]')
        for ch in 'NICOISE': tap(pg, f'.kb button[data-k="{ch}"]')
        for d in '28': pg.locator(f'.pad2 button[data-k="{d}"]').click()
        tap(pg, 'button[data-a="newYes"]'); pg.wait_for_timeout(300)
        it = j('menu')['categories'][-1]['items'][0]; assert it['name'] == 'Nicoise' and it['price'] == 28, it
        tap(pg, 'button[data-a="delItem"]'); tap(pg, 'button[data-a="confirmYes"]')
        tap(pg, 'button[data-a="closeCat"]'); pg.locator('button[data-a="delCat"]').last.click(); tap(pg, 'button[data-a="confirmYes"]')
        pg.wait_for_timeout(300); assert j('menu')['categories'][-1]['name'] != 'Salades'
        tap(pg, 'button[data-a="toggleEdit"]'); print('menu editing ok')

        # the ticket being typed survives a reload
        tap(pg, '.qt', has_text='Thé à la menthe'); pg.reload(); pg.wait_for_selector('.top'); pg.wait_for_timeout(300)
        assert pg.locator('.ln').count() == 1, 'draft lost'; tap(pg, 'button[data-a="clear"]'); print('draft ok')

        # journal: print, delete a wrong ticket, close the day
        tap(pg, 'button[data-a="journal"]'); pg.wait_for_timeout(200)
        tap(pg, 'button[data-a="printJournal"]'); pg.wait_for_timeout(300)
        pg.locator('button[data-a="delTicket"][data-n="2"]').click(); tap(pg, 'button[data-a="confirmYes"]'); pg.wait_for_timeout(300)
        assert j('service')['tickets'][1].get('deleted'), 'not deleted'
        assert '35 DH' in pg.locator('.stats').inner_text(); shot(pg, '07-journal.png'); print('delete ticket ok')
        tap(pg, 'button[data-a="askClose"]'); tap(pg, 'button[data-a="doClose"]')
        pg.wait_for_selector('text=Journée clôturée', timeout=20000); shot(pg, '08-closed.png')
        reports = os.listdir(DESK / 'Rapports Touch POS')
        assert reports and reports[0].startswith('Daily-Report-') and reports[0].endswith('-Service-1.pdf'), reports
        assert j('service')['open'] is False and any((DATA / 'Backups').iterdir())
        print('day closed ok', reports); tap(pg, 'button[data-a="pageClose"]')

        # settings: test print, accents, USB backup
        tap(pg, 'button[data-a="settings"]'); pg.wait_for_timeout(400); shot(pg, '09-settings.png')
        tap(pg, 'button[data-a="testPrint"]'); pg.wait_for_timeout(300)
        tap(pg, 'button[data-a="setCp"][data-v="cp858"]'); pg.wait_for_timeout(200); assert j('settings')['codepage'] == 'cp858'
        tap(pg, 'button[data-a="usbBackup"]'); pg.wait_for_selector('text=Copie terminée', timeout=20000)
        assert (USB / 'Touch-POS-Backup').exists(); tap(pg, 'button[data-a="pageClose"]'); print('settings ok')

        # the next sale opens service 2; then quit
        tap(pg, '.qt', has_text='Café au lait'); tap(pg, '.pay'); pg.wait_for_selector('text=Ticket imprimé')
        assert j('service')['number'] == 2; tap(pg, 'button[data-a="next"]'); print('service 2 ok')
        tap(pg, 'button[data-a="exitAsk"]'); tap(pg, 'button[data-a="exitYes"]'); pg.wait_for_timeout(1200)
        b.close()
    proc.wait(timeout=5); print('companion exited with', proc.returncode)
finally:
    if proc.poll() is None: proc.kill()
    shutil.rmtree(TMP, ignore_errors=True); shutil.rmtree(USB, ignore_errors=True)

assert not errors, errors
print('ALL OK')
