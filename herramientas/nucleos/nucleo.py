#!/usr/bin/env python3
"""nucleo.py SOURCE.c OUT_arm64.s: compiles SOURCE with clang and writes its functions as Go assembly.

Go's assembler lacks many vector instructions, so every one goes encoded, with what it does next to it. The functions to write are
the ones after a comment "//go name(arguments as in Go)" in SOURCE; all of its arguments are integers or pointers, at most eight. They
have to be leaves, without constants in memory or anything on the stack."""
import re
import subprocess
import sys
import tempfile

src, out = sys.argv[1:]
c = open(src).read()
with tempfile.NamedTemporaryFile(suffix=".o") as o:
    subprocess.run(["clang", "-arch", "arm64", "-O2", "-fno-unroll-loops", "-fno-vectorize", "-fno-slp-vectorize", "-c", src, "-o", o.name], check=True)
    listing = subprocess.run(["otool", "-tvj", o.name], capture_output=True, text=True, check=True).stdout
code, now = {}, None
for l in listing.split("\n"):
    if m := re.match(r"^_(\w+):$", l):
        now = code[m[1]] = []
    elif m := re.match(r"^([0-9a-f]{16})\t([0-9a-f]{8})\t(.*)$", l):
        now.append((int(m[1], 16), m[2], re.sub(r"\s+", " ", m[3]).strip()))
head = re.match(r"(?://.*\n)+", c)[0]
res = ['#include "textflag.h"\n\n' + head + "// Written by herramientas/nucleos/nucleo.py from " + src.rsplit("/", 1)[-1] + ": change that one.\n"]
for name, sig in re.findall(r"^//go (\w+)\((.*)\)$", c, re.M):
    ins = code[name]
    # V8 to V15 and R19 to R26 belong to nobody in Go: saving them would only move the stack pointer.
    own = r"(?:d\d+|x19|x2[0-6])"
    skip = [i for i, (_, _, t) in enumerate(ins) if re.match(rf"(?:stp|ldp) {own}, {own}, \[sp|(?:str|ldr) {own}, \[sp", t)]
    at = {a: i for i, (a, _, _) in enumerate(ins)}
    for i, (_, _, t) in enumerate(ins):
        if m := re.match(r"(?:b(?:\.\w+)?|cbn?z \w+,|tbn?z \w+, #\w+,) ?(0x[0-9a-f]+)$", t):
            j = at[int(m[1], 16)]
            assert not any(min(i, j) <= k <= max(i, j) for k in skip), (name, t)
        assert i in skip or not re.search(r"\b(sp|[xw]18|[xw]2[789]|x30|adrp|bl)\b", t), (name, t)
    args = [a.split()[0] for a in sig.split(",")]
    res.append(f"\n// func {name}({sig})\nTEXT ·{name}(SB), NOSPLIT, $0-{8 * len(args)}\n")
    res += [f"\tMOVD {a}+{8 * i}(FP), R{i}\n" for i, a in enumerate(args)]
    for i, (a, w, t) in enumerate(ins):
        if t == "ret":
            res.append("\tRET\n")
        elif i not in skip:
            if re.match(r"(b|cb|tb)", t):   # where to, counted from here
                t = re.sub(r"0x[0-9a-f]+$", lambda m: "%+d" % (int(m[0], 16) - a), t)
            res.append(f"\tWORD $0x{w.upper()} // {t}\n")
open(out, "w").write("".join(res))
