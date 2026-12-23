"""Cut the manual's rounded heading font down to the characters its headings use.

    pip install fonttools brotli
    python3 scripts/heading-font.py <unpacked npm package @fontsource-variable/chiron-goround-tc>

Writes docs/public/fonts/heading-{latin,cjk}.woff2, and heading-font.txt beside
this script: the list docs-checks.ts holds the headings against.
"""
import json
import re
import sys
import tempfile
from pathlib import Path

from fontTools import subset
from fontTools.merge import Merger
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont

SITE = Path(__file__).resolve().parent.parent
FONTS = SITE / 'docs/public/fonts'
WEIGHT = 750

# The font centres its Chinese punctuation, the Traditional way; Simplified text
# sets these marks low and to the left. (x, y) in thousandths of an em.
SIMPLIFIED = {'、': (-280, -300), '，': (-310, -260), '。': (-260, -270), '：': (-300, 0), '？': (-190, 0), '！': (-300, 0)}
# The 404 page's own words.
NOT_FOUND = '这一页不在这儿'


def heading_characters():
    found = set(NOT_FOUND)
    for page in [*SITE.glob('docs/en/**/*.md'), *SITE.glob('docs/zh-cn/**/*.md')]:
        text = re.sub(r'^```.*?^```', '', page.read_text('utf8'), flags=re.S | re.M)
        for heading in re.findall(r'^#{1,3} (.+)$', text, re.M):
            found |= set(re.sub(r'`[^`]*`', '', heading))
    return {c for c in found if ord(c) > 0x2E7F} | set(SIMPLIFIED) | set('（）')


def ranges(text):
    points = set()
    for part in re.sub(r'[Uu]\+', '', text).split(','):
        first, _, last = part.strip().partition('-')
        points |= set(range(int(first, 16), int(last or first, 16) + 1))
    return points


def cut(package, characters, name):
    missing = {ord(c) for c in characters}
    with tempfile.TemporaryDirectory() as folder:
        parts = []
        for slice_name, unicode_range in json.loads((package / 'unicode.json').read_text()).items():
            here = missing & ranges(unicode_range)
            if not here:
                continue
            missing -= here
            font = TTFont(package / f'files/chiron-goround-tc-{slice_name.strip("[]")}-wght-normal.woff2')
            font = instantiateVariableFont(font, {'wght': WEIGHT})
            options = subset.Options()
            options.layout_features, options.name_IDs, options.notdef_outline = [], [1, 2, 4, 6], True
            subsetter = subset.Subsetter(options)
            subsetter.populate(unicodes=here)
            subsetter.subset(font)
            for table in ('GSUB', 'GPOS', 'GDEF', 'STAT', 'HVAR', 'MVAR', 'avar', 'vhea', 'vmtx', 'VORG', 'BASE'):
                if table in font:
                    del font[table]
            font.flavor = None
            parts.append(f'{folder}/{len(parts)}.ttf')
            font.save(parts[-1])
        if missing:
            sys.exit(f'{name}: the font has no {"".join(map(chr, sorted(missing)))}')
        font = Merger().merge(parts)

    # The licence reserves no name, but a changed font should not pass as the original.
    for record in font['name'].names:
        if record.nameID in (1, 4, 6):
            record.string = 'LumilioRound'
    glyphs, cmap = font['glyf'], font.getBestCmap()
    for mark, (x, y) in SIMPLIFIED.items():
        if ord(mark) in cmap:
            glyph = glyphs[cmap[ord(mark)]]
            glyph.coordinates.translate((x, y))
            glyph.recalcBounds(glyphs)
            advance, _ = font['hmtx'][cmap[ord(mark)]]
            font['hmtx'][cmap[ord(mark)]] = (advance, glyph.xMin)
    font.flavor = 'woff2'
    font.save(FONTS / f'{name}.woff2')


if __name__ == '__main__':
    package = Path(sys.argv[1])
    latin = {chr(c) for c in range(0x20, 0x7F)} | set('’“”–—·')
    cjk = heading_characters()
    cut(package, latin, 'heading-latin')
    cut(package, cjk, 'heading-cjk')
    (SITE / 'scripts/heading-font.txt').write_text(''.join(sorted(latin)) + '\n' + ''.join(sorted(cjk)) + '\n', 'utf8')
