"""Render tools/og-image.html to site/og-image.png (1200 x 630)."""
import pathlib
from playwright.sync_api import sync_playwright
ROOT = pathlib.Path(__file__).resolve().parent.parent
with sync_playwright() as p:
    b = p.chromium.launch(); pg = b.new_page(viewport={'width': 1200, 'height': 630})
    pg.goto((ROOT / 'tools' / 'og-image.html').as_uri()); pg.wait_for_timeout(500)
    pg.locator('.card').screenshot(path=str(ROOT / 'site' / 'og-image.png')); b.close()
print('og ok')
