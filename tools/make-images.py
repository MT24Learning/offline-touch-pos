"""Export the category pictures drawn in tools/category-art.html to seed/images/<id>.webp (260 px)."""
import io, pathlib
from PIL import Image
from playwright.sync_api import sync_playwright

ROOT = pathlib.Path(__file__).resolve().parent.parent
OUT = ROOT / 'seed' / 'images'
OUT.mkdir(parents=True, exist_ok=True)

with sync_playwright() as p:
    browser = p.chromium.launch()
    page = browser.new_page(device_scale_factor=1)
    page.goto((ROOT / 'tools' / 'category-art.html').as_uri())
    for svg in page.locator('svg[id]').all():
        name = svg.get_attribute('id')
        png = svg.screenshot()
        Image.open(io.BytesIO(png)).convert('RGB').resize((260, 260)).save(OUT / f'{name}.webp', 'WEBP', quality=88)
        print('wrote', name)
    browser.close()
