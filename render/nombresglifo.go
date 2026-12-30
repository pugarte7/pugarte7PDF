package render

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"
)

// listaAdobe es la Adobe Glyph List entera (de agl-aglfn; Copyright 2002-2019 Adobe, licencia BSD de tres cláusulas): una línea por
// nombre, "nombre;código", por orden, tras unas de comentario que empiezan por #.
//
//go:embed glyphlist.txt
var listaAdobe string

// runaAdobe busca un nombre en la lista de Adobe: 0 si no está o si son varios caracteres.
func runaAdobe(n string) rune {
	lo, hi := 0, len(listaAdobe)
	for lo < hi {
		i := lo + strings.LastIndexByte(listaAdobe[lo:(lo+hi)/2], '\n') + 1
		linea, _, _ := strings.Cut(listaAdobe[i:hi], "\n")
		nombre, codigo, _ := strings.Cut(linea, ";")
		switch {
		case nombre < n:
			lo = i + len(linea) + 1
		case nombre > n:
			hi = i
		default:
			v, _ := strconv.ParseUint(codigo, 16, 32)
			return rune(v)
		}
	}
	return 0
}

// gemelas: los signos que Unicode tiene dos veces. La lista de Adobe da a sus nombres el primer código; una fuente puede traer solo
// el otro.
var gemelas = [...][2]rune{
	{' ', 0xA0}, {'-', 0xAD}, {0xAF, 0x2C9}, {0xB5, 0x3BC}, {0xB7, 0x2219}, {0x2044, 0x2215}, {0x2126, 0x3A9}, {0x2206, 0x394},
	{0x162, 0x21A}, {0x163, 0x21B}, {0x2329, 0x3008}, {0x232A, 0x3009},
	// Las piezas de Symbol, que hasta Unicode 3.2 no tuvieron más código que uno privado de Adobe.
	{0xF8E5, 0x203E}, {0xF8E6, 0x23D0}, {0xF8E7, 0x23AF}, {0xF8E8, 0xAE}, {0xF8E9, 0xA9}, {0xF8EA, 0x2122}, {0xF8EB, 0x239B},
	{0xF8EC, 0x239C}, {0xF8ED, 0x239D}, {0xF8EE, 0x23A1}, {0xF8EF, 0x23A2}, {0xF8F0, 0x23A3}, {0xF8F1, 0x23A7}, {0xF8F2, 0x23A8},
	{0xF8F3, 0x23A9}, {0xF8F4, 0x23AA}, {0xF8F5, 0x23AE}, {0xF8F6, 0x239E}, {0xF8F7, 0x239F}, {0xF8F8, 0x23A0}, {0xF8F9, 0x23A4},
	{0xF8FA, 0x23A5}, {0xF8FB, 0x23A6}, {0xF8FC, 0x23AB}, {0xF8FD, 0x23AC}, {0xF8FE, 0x23AD},
}

// gemela da el otro código de un signo que está dos veces, o 0.
func gemela(r rune) rune {
	for _, p := range gemelas {
		switch r {
		case p[0]:
			return p[1]
		case p[1]:
			return p[0]
		}
	}
	return 0
}

// runaANombre: el nombre de cada carácter de las codificaciones del PDF (los del juego latino, que son también las primeras cadenas
// de CFF) y de los que Mac OS Roman tiene de más.
var runaANombre = sync.OnceValue(func() map[rune]string {
	m := map[rune]string{}
	mas := strings.Fields("Euro notequal infinity lessequal greaterequal partialdiff summation product pi integral Omega radical " +
		"approxequal Delta lozenge apple")
	for _, n := range append(mas, cadenasCFF()[1:229]...) {
		m[runaDeNombre(n)] = n
	}
	return m
})

func nombreDeRuna(r rune) string {
	m := runaANombre()
	if n, ok := m[r]; ok {
		return n
	}
	return m[gemela(r)]
}

func runaDeNombre(n string) rune {
	if n == "" {
		return 0
	}
	if len(n) == 1 {
		return rune(n[0])
	}
	if r, ok := nombresGlifo[n]; ok {
		return r
	}
	if r := runaAdobe(n); r != 0 {
		return r
	}
	if i := strings.IndexByte(n, '.'); i > 0 { // a.sc, one.alt
		return runaDeNombre(n[:i])
	}
	if strings.HasPrefix(n, "uni") && len(n) >= 7 {
		if v, err := strconv.ParseUint(n[3:7], 16, 32); err == nil {
			return rune(v)
		}
	}
	if strings.HasPrefix(n, "u") && len(n) >= 5 && len(n) <= 7 {
		if v, err := strconv.ParseUint(n[1:], 16, 32); err == nil {
			return rune(v)
		}
	}
	return 0
}
