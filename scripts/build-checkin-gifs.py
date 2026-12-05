"""Rebuild the embedded GIFs with ImageMagick; no runtime build is required."""
from pathlib import Path
import math
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
ART = ROOT / 'assets/checkin-punchcards'
OUT = ROOT / 'web/checkins'


def run(*args):
    subprocess.run(['magick', *map(str, args)], check=True)


with tempfile.TemporaryDirectory() as directory:
    work = Path(directory)
    for punch in range(1, 11):
        frames = []
        for frame in range(30):
            impact = frame >= 12
            args = ['-size', '600x410', 'xc:none', '-fill', '#24182e', '-draw', 'roundrectangle 12,74 588,398 24,24',
                    '-fill', '#fff1d2', '-draw', 'roundrectangle 18,68 582,388 22,22',
                    '-stroke', '#ddc7a4', '-strokewidth', '2', '-fill', 'none', '-draw', 'roundrectangle 30,80 570,376 16,16',
                    '-stroke', 'none', '-fill', '#422039', '-font', 'DejaVu-Sans-Bold', '-pointsize', '25',
                    '-gravity', 'NorthWest', '-annotate', '+48+94', 'PHAT BEETS',
                    '-fill', '#94647c', '-pointsize', '11', '-annotate', '+48+127', 'CHECK IN.  ROOT DOWN.']
            for spot in range(10):
                x, y = 88 + spot % 5 * 106, 205 + spot // 5 * 112
                args += ['-fill', '#ead8bc', '-draw', f'circle {x},{y} {x+38},{y}',
                         '-fill', '#b59b83', '-pointsize', '12', '-annotate', f'+{x-4}+{y+3}', str(spot+1)]
                if spot < punch-1 or (spot == punch-1 and impact):
                    args += ['-fill', '#45213a', '-draw', f'circle {x},{y} {x+37},{y}',
                             ART/'beet.png', '-geometry', f'+{x-31}+{y-38}', '-composite']
            x, y = 88 + (punch-1) % 5 * 106, 205 + (punch-1) // 5 * 112
            # Approach the next slot, press, then lift clear to reveal the new beet.
            if frame < 23:
                if frame < 8:
                    lift = 130 * (1-frame/8)**2
                elif frame < 12:
                    lift = -12 * (frame-8)/4
                elif frame < 15:
                    lift = -12
                else:
                    lift = 220 * ((frame-15)/8)**2
                args += [ART/'puncher.png', '-geometry', f'+{x-70}+{round(y-125-lift)}', '-composite']
            if 12 <= frame < 20:
                for bit in range(8):
                    angle = bit * math.pi/4
                    radius = 35 + (frame-12)*6
                    bx, by = x+math.cos(angle)*radius, y+math.sin(angle)*radius
                    args += ['-fill', ['#ed408f', '#83bd42', '#e2ab44'][bit%3], '-draw', f'circle {bx},{by} {bx+3},{by}']
            path = work / f'{punch}-{frame}.png'
            run(*args, path)
            frames.append(path)
        # No loop extension: each redemption punches once and holds the finished card.
        run('-dispose', 'background', '-delay', '6', *frames[:-1], '-delay', '160', frames[-1], '-layers', 'Optimize', '-loop', '1', OUT/f'punch-{punch}.gif')
print('Wrote ten punch-card GIFs to web/checkins/')
