"""Rebuild the committed Android PNGs after editing app/brand/*.svg.

Asset authoring only: python -m pip install Pillow PyMuPDF
"""
from pathlib import Path
from io import BytesIO

import pymupdf
from PIL import Image, ImageDraw

app = Path(__file__).resolve().parents[1] / 'app'


def render(mode, size, scale):
    with pymupdf.open(app / 'brand' / f'{mode}.svg') as doc:
        pixels = doc[0].get_pixmap(matrix=pymupdf.Matrix(3, 3), alpha=True)
        art = Image.open(BytesIO(pixels.tobytes('png'))).convert('RGBA')
    width = round(size * scale)
    layer = Image.new('RGBA', (size, size))
    # Optical centre of the approved artwork is a little above its viewBox centre.
    layer.alpha_composite(art.resize((width, width), Image.Resampling.LANCZOS),
                          ((size - width) // 2, round((size - width) / 2 + width * 0.02)))
    return layer


# Android crops 108dp artwork to 72dp; keep the entire silhouette inside 66dp.
render('light', 1024, 0.56).save(app / 'resources/icon-foreground.png')
night = app / 'android-res/drawable-xxxhdpi/one2all_night.png'
night.parent.mkdir(parents=True, exist_ok=True)
render('dark', 432, 0.56).save(night)

# Fallback icon for hosts without adaptive icon support.
icon = Image.new('RGBA', (3072, 3072))
ImageDraw.Draw(icon).rounded_rectangle((0, 0, 3071, 3071), 700, fill='white')
icon.alpha_composite(render('light', 3072, 0.84))
icon.resize((1024, 1024), Image.Resampling.LANCZOS).save(app / 'resources/icon.png')
