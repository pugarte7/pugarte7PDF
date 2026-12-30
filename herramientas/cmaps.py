#!/usr/bin/env python3
"""Writes render/cmaps.bin, the predefined CMaps (ISO 32000-1, 9.7.5.2), from Adobe's cmap-resources.

    cmaps.py FOLDER_OF_CMAP_RESOURCES

Numbers are varints (7 bits a byte, the low ones first); a text is its size and its bytes. The file has:

- the sets of ranges (codespaces and notdef): how many, and of each one how many ranges; of a range: bytes of its codes, first, last, CID
- the tables: how many, and of each one its base (0 none, else its number + 1), the size of its data and its data
- the CMaps: how many, and of each one: name, character collection, table, form of the codes, WMode, set of codespaces, set of notdef ranges

A table maps codes to CIDs and holds only what differs from its base. Its data, deflated, are how many ranges it has of codes of 1, 2, 3 and 4
bytes, then the codes between each range and the one before, then the length of each range minus one, and then the CIDs: 0 if the code has none
though the base gives it one, else 1 + the distance (zigzag) from the CID that would follow the last one.

The CMaps of a family in UTF-8, UTF-16 and UTF-32 share a table by character, as if its codes were UTF-32. That is what the form says: 0 the codes
as they are, 1 UTF-16 (and UCS-2), 2 UTF-8, 3 UTF-32.
"""
import glob, os, re, sys, zlib

# The CMaps that are nearly another one. The vertical ones start from the CMap that they name with usecmap.
BASE = {
    "UniJIS-UCS2-H": "UniJIS-UTF16-H", "UniJIS2004-UTF16-H": "UniJIS-UTF16-H", "UniJISX0213-UTF32-H": "UniJIS-UTF16-H",
    "UniJISX02132004-UTF32-H": "UniJIS2004-UTF16-H", "UniJISX02132004-UTF32-V": "UniJISX0213-UTF32-V",
    "78ms-RKSJ-H": "90ms-RKSJ-H", "90msp-RKSJ-H": "90ms-RKSJ-H", "90pv-RKSJ-H": "90ms-RKSJ-H", "83pv-RKSJ-H": "90ms-RKSJ-H",
    "RKSJ-H": "90ms-RKSJ-H", "Ext-RKSJ-H": "90ms-RKSJ-H", "Add-RKSJ-H": "90ms-RKSJ-H", "78-RKSJ-H": "RKSJ-H",
    "78-EUC-H": "EUC-H", "78-H": "H", "Ext-H": "H", "Add-H": "H", "NWP-H": "H",
    "UniCNS-UCS2-H": "UniCNS-UTF16-H", "B5-H": "ETen-B5-H", "B5pc-H": "ETen-B5-H", "HKscs-B5-H": "ETen-B5-H", "ETHK-B5-H": "HKscs-B5-H",
    "HKdla-B5-H": "ETen-B5-H", "HKdlb-B5-H": "ETen-B5-H", "HKgccs-B5-H": "ETen-B5-H", "HKm314-B5-H": "ETen-B5-H", "HKm471-B5-H": "ETen-B5-H",
    "CNS-EUC-V": "CNS-EUC-H",
    "UniGB-UCS2-H": "UniGB-UTF16-H", "GBKp-EUC-H": "GBK-EUC-H", "GBK2K-H": "GBK-EUC-H", "GBpc-EUC-H": "GB-EUC-H", "GBT-EUC-H": "GB-EUC-H",
    "GBTpc-EUC-H": "GBT-EUC-H", "GBT-H": "GB-H",
    "UniKS-UCS2-H": "UniKS-UTF16-H", "KSCms-UHC-H": "KSC-EUC-H", "KSCms-UHC-HW-H": "KSCms-UHC-H", "KSCpc-EUC-H": "KSC-EUC-H",
}
FORMS = {"UCS2": 1, "UTF16": 1, "UTF8": 2, "UTF32": 3}


class CMap:
    def __init__(self, path):
        t = re.sub(r"%[^\n]*", "", open(path, encoding="latin-1").read())
        self.name = os.path.basename(path)
        self.collection = re.search(r"/Ordering\s*\((\w+)\)", t).group(1)
        self.form = next((v for k, v in FORMS.items() if self.name.startswith("Uni") and k in self.name), 0)
        m = re.search(r"/WMode\s+(\d+)", t)
        self.wmode = int(m.group(1)) if m else 0
        m = re.search(r"/(\S+)\s+usecmap", t)
        self.use = m.group(1) if m else None
        self.spaces, self.own, self.notdef = [], [], []
        where = {"codespace": self.spaces, "cid": self.own, "notdef": self.notdef}
        for kind, what, body in re.findall(r"begin(codespace|cid|notdef)(range|char)(.*?)end\1\2", t, re.S):
            hexa = r"<([0-9a-fA-F]+)>\s*"
            for x in re.findall(hexa * (2 if what == "range" else 1) + (r"(\d+)" if kind != "codespace" else ""), body):
                lo, hi = x[0], x[1] if what == "range" else x[0]
                assert len(lo) == len(hi) and len(lo) in (2, 4, 6, 8)
                where[kind].append((len(lo) // 2, int(lo, 16), int(hi, 16), int(x[-1]) if kind != "codespace" else 0))


def character(form, n, code):
    """The code of a CMap of characters, as if it were UTF-32."""
    if form == 1 and n == 4:
        hi, lo = code >> 16, code & 0xFFFF
        assert 0xD800 <= hi < 0xDC00 <= lo < 0xE000
        return 0x10000 + (hi - 0xD800 << 10) + lo - 0xDC00
    if form == 2:
        return ord(code.to_bytes(n, "big").decode("utf-8", "surrogatepass"))
    return code


def varint(v):
    o = bytearray()
    while v > 127:
        o.append(v & 127 | 128)
        v >>= 7
    return bytes(o + bytes([v]))


def text(s):
    return varint(len(s)) + s.encode()


def table(full, base):
    """The data of a table: {(bytes, code): CID} in what it differs from its base."""
    own = {k: v for k, v in full.items() if base.get(k) != v}
    own.update((k, None) for k in base if k not in full)
    ranges = []
    for (n, c), cid in sorted(own.items(), key=lambda e: e[0]):
        if ranges:
            m, lo, hi, first = ranges[-1]
            if m == n and hi + 1 == c and (cid is None) == (first is None) and (cid is None or first + c - lo == cid):
                ranges[-1][2] = c
                continue
        ranges.append([n, c, c, cid])
    gaps, lengths, cids = [], [], []
    last, following = (0, 0), 0
    for n, lo, hi, cid in ranges:
        gaps.append(lo - (last[1] if last[0] == n else 0))
        lengths.append(hi - lo)
        last = n, hi + 1
        if cid is None:
            cids.append(0)
            continue
        d = cid - following
        cids.append(1 + (2 * d if d >= 0 else -2 * d - 1))
        following = cid + hi - lo + 1
    raw = b"".join(map(varint, [sum(r[0] == n for r in ranges) for n in (1, 2, 3, 4)] + gaps + lengths + cids))
    z = zlib.compressobj(9, zlib.DEFLATED, -15, 9)
    return z.compress(raw) + z.flush()


def main(folder):
    paths = glob.glob(folder + "/*/CMap/*") + glob.glob(folder + "/deprecated/*/CMap/*")
    maps = {c.name: c for c in map(CMap, paths) if not c.name.startswith(("Adobe-", "Identity-"))}
    fulls = {}

    def full(name):
        if name not in fulls:
            c = maps[name]
            m = dict(full(c.use)) if c.use else {}
            for n, lo, hi, cid in c.own:
                for v in range(lo, hi + 1):
                    m[(4, character(c.form, n, v)) if c.form else (n, v)] = cid + v - lo
            fulls[name] = m
        return fulls[name]

    sets, tables, numbers, entries = [], [], {}, []

    def of_set(ranges):
        if ranges not in sets:
            sets.append(ranges)
        return sets.index(ranges)

    def inherited(name, what):
        c = maps[name]
        own = getattr(c, what)
        return inherited(c.use, what) + own if c.use else own

    def number(name):
        """The table of a CMap; one of those already made if they are equal."""
        if name in numbers:
            return numbers[name]
        for other in numbers:
            if (maps[other].form > 0) == (maps[name].form > 0) and other[:4] == name[:4] and fulls[other] == full(name):
                break
        else:
            base = BASE.get(name) or maps[name].use
            if base:
                number(base)
            tables.append((numbers[base] + 1 if base else 0, table(full(name), full(base) if base else {})))
            numbers[name] = len(tables) - 1
            return numbers[name]
        numbers[name] = numbers[other]
        return numbers[name]

    # The UTF-16 ones first: the others of the family have the same table.
    for name in sorted(maps, key=lambda n: ("UTF16" not in n, n)):
        number(name)
    for name in sorted(maps):
        c = maps[name]
        entries.append(text(name) + text(c.collection) + b"".join(map(varint, (
            numbers[name], c.form, c.wmode, of_set(inherited(name, "spaces")), of_set(inherited(name, "notdef"))))))
    out = varint(len(sets)) + b"".join(varint(len(s)) + b"".join(varint(v) for r in s for v in r) for s in sets)
    out += varint(len(tables)) + b"".join(varint(b) + varint(len(d)) + d for b, d in tables)
    out += varint(len(entries)) + b"".join(entries)
    target = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "render", "cmaps.bin")
    with open(target, "wb") as f:
        f.write(out)
    print("%d CMaps, %d tables, %d bytes" % (len(entries), len(tables), len(out)))
    if "-v" in sys.argv:
        for name, k in sorted(numbers.items(), key=lambda e: -len(tables[e[1]][1])):
            print("%-24s table %3d base %3d %6d bytes" % (name, k, tables[k][0] - 1, len(tables[k][1])))


if __name__ == "__main__":
    main(sys.argv[1])
