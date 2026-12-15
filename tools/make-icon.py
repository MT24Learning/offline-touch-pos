"""Render tools/icon.svg to installer/touchpos.ico (16 to 256 px) and site/icon.png."""
import io, pathlib
from PIL import Image
from playwright.sync_api import sync_playwright
ROOT = pathlib.Path(__file__).resolve().parent.parent
with sync_playwright() as p:
    b = p.chromium.launch(); pg = b.new_page()
    pg.set_content('<body style="margin:0;background:transparent">' + (ROOT / 'tools' / 'icon.svg').read_text() + '</body>')
    png = pg.locator('svg').screenshot(omit_background=True); b.close()
im = Image.open(io.BytesIO(png)).convert('RGBA')
im.save(ROOT / 'installer' / 'touchpos.ico', sizes=[(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)])
im.resize((180, 180), Image.LANCZOS).save(ROOT / 'site' / 'icon.png')
print('icon ok')
