package render

import (
	"slices"
	"strings"

	"pugarte7pdf/pdf"
)

// Anotaciones (ISO 32000-1, 12.5): apuntes a mano, sellos, subrayados, campos de formulario... Se dibujan con
// su apariencia normal (/AP /N), encima del contenido y en el orden de /Annots. A las de marcado que no traen
// apariencia se les hace una (ver aparienciaPropia); las demás no se dibujan.

// Bits de /F (tabla 165).
const (
	anotInvisible = 1 << 0 // Invisible: no se ve si no se sabe de qué tipo es
	anotOculta    = 1 << 1 // Hidden
	anotSinGirar  = 1 << 4 // NoRotate: derecha aunque la página esté girada
	anotSinVista  = 1 << 5 // NoView: solo se imprime
)

// tiposAnotacion: los de la tabla 169.
var tiposAnotacion = strings.Fields("Text Link FreeText Line Square Circle Polygon PolyLine Highlight Underline Squiggly StrikeOut Stamp Caret Ink Popup " +
	"FileAttachment Sound Movie Widget Screen PrinterMark TrapNet Watermark 3D Redact")

// anotaciones dibuja las de la página. it, recién creado sobre el lienzo de la página, con su CTM.
func (it *Interprete) anotaciones(p *pdf.Pagina) {
	for _, o := range it.doc.Arr(p.Dict["Annots"]) {
		if a := it.doc.Dic(o); a != nil {
			it.anotacion(a, rotacion(p))
		}
	}
}

// anotacion dibuja una en una página girada giro grados.
func (it *Interprete) anotacion(a pdf.Dict, giro int) {
	d := it.doc
	f, _ := pdf.Int(d.Resolver(a["F"]))
	tipo := d.Nombre(a["Subtype"])
	if f&(anotOculta|anotSinVista) != 0 || f&anotInvisible != 0 && !slices.Contains(tiposAnotacion, string(tipo)) {
		return
	}
	if tipo == "Popup" { // la ventana de una nota: solo existe abierta, en un lector interactivo
		return
	}
	if oc := a["OC"]; oc != nil && !it.visibleOC(oc) {
		return
	}
	s := apariencia(d, a)
	if s == nil {
		// Con una apariencia para cada estado y ninguna para el suyo, no hay nada que dibujar.
		if _, estados := d.Resolver(d.Dic(a["AP"])["N"]).(pdf.Dict); !estados {
			if s = aparienciaPropia(d, a); s != nil {
				it.formulario(s)
			}
		}
		return
	}
	if oc := s.Dict["OC"]; oc != nil && !it.visibleOC(oc) {
		return
	}
	rect := d.Nums(a["Rect"])
	m, ok := matrizApariencia(rect, d.Nums(s.Dict["BBox"]), d.Nums(s.Dict["Matrix"]))
	if !ok {
		return
	}
	// Una nota (Text) se porta como si llevase siempre NoRotate (12.5.6.4). Lo que no se mueve es la esquina de arriba a la
	// izquierda de su /Rect.
	if giro != 0 && (f&anotSinGirar != 0 || tipo == "Text") {
		r := norm([4]float64(rect[:4]))
		m = m.Mul(Matriz{1, 0, 0, 1, -r[0], -r[3]}).Mul(cuartosDeGiro[giro/90]).Mul(Matriz{1, 0, 0, 1, r[0], r[3]})
	}
	previo := it.gs.CTM
	it.gs.CTM = m.Mul(previo)
	it.formulario(s)
	it.gs.CTM = previo
}

// cuartosDeGiro: 0, 90, 180 y 270 grados en contra de las agujas del reloj, exactos.
var cuartosDeGiro = [4]Matriz{Identidad, {0, 1, -1, 0, 0, 0}, {-1, 0, 0, -1, 0, 0}, {0, -1, 1, 0, 0, 0}}

// apariencia da el formulario de /AP /N; si tiene varios estados (una casilla marcada o no), el de /AS.
func apariencia(d *pdf.Doc, a pdf.Dict) *pdf.Stream {
	n := d.Resolver(d.Dic(a["AP"])["N"])
	if s, ok := n.(*pdf.Stream); ok {
		return s
	}
	estados, ok := n.(pdf.Dict)
	if !ok {
		return nil
	}
	estado := d.Nombre(a["AS"])
	if estado == "" {
		estado = "Off"
	}
	return d.Str(estados[estado])
}

// matrizApariencia es la matriz A del algoritmo 8.1: lleva la caja de la apariencia, ya transformada por su
// /Matrix, al /Rect de la anotación.
func matrizApariencia(rect, caja, matriz []float64) (Matriz, bool) {
	if len(rect) < 4 || len(caja) < 4 {
		return Matriz{}, false
	}
	m := Identidad
	if len(matriz) == 6 {
		m = Matriz(matriz)
	}
	r := norm([4]float64(rect[:4]))
	b := norm([4]float64(caja[:4]))
	t := Rect{b[0], b[1], b[2], b[3]}.Transformar(m)
	if t.Vacio() {
		return Matriz{}, false
	}
	kx, ky := (r[2]-r[0])/(t.X1-t.X0), (r[3]-r[1])/(t.Y1-t.Y0)
	a := Matriz{kx, 0, 0, ky, r[0] - t.X0*kx, r[1] - t.Y0*ky}
	return a, a.Finita()
}
