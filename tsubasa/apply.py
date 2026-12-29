"""Apply the outbound to a clean upstream Mihomo checkout. Refuse ambiguous edits."""
from pathlib import Path
import shutil
import sys

src = Path(__file__).resolve().parent
root = Path(sys.argv[1]).resolve()
if not (root / 'go.mod').read_text().startswith('module github.com/metacubex/mihomo\n'):
    raise SystemExit('Expected the Mihomo Go module')

def insert(filename, anchor, part):
    path = root / filename
    data = path.read_text()
    if data.count(anchor) != 1 or part in data:
        raise SystemExit(f'Upstream changed: review {filename}')
    path.write_text(data.replace(anchor, part + anchor), newline='\n')

for folder, name in [('adapter/outbound', 'tsubasa.go'), ('adapter', 'tsubasa_test.go'),
                     ('common/convert', 'tsubasa_link.go')]:
    target = root / folder / name
    if target.exists():
        raise SystemExit(f'Upstream already provides {target}')
    shutil.copyfile(src / name, target)

insert('constant/adapters.go', '\n)\n\nconst (\n\tDefaultTCPTimeout', '\n\tTsubasa')
insert('constant/adapters.go', '\tcase GostRelay:\n', '\tcase Tsubasa:\n\t\treturn "Tsubasa"\n')
insert('adapter/parser.go', '\tcase "ss":\n', '''\tcase "tsubasa":
\t\to := outbound.TsubasaOption{BasicOption: basicOption, UDP: true, FEC: true, HARQ: true, Streams: true, Paths: 4, MTU: 1452}
\t\tif err = decoder.Decode(mapping, &o); err == nil {
\t\t\tproxy, err = outbound.NewTsubasa(o)
\t\t}
''')
insert('common/convert/converter.go', '\t\tcase "hysteria":\n', '''\t\tcase "tsubasa":
\t\t\tif node := tsubasaLink(line, names); node != nil {
\t\t\t\tproxies = append(proxies, node)
\t\t\t}
''')
