# pugarte7PDF

Un lector de PDF en Go puro: sin cgo, sin MuPDF y sin PDFium. Compite en [PDF Arena](https://pdf-arena.com).

Nace de la versión 0.1.10 de [goPDF](https://github.com/antooro/goPDF), de antooro (licencia MIT). Casi todo el motor es
suyo, y este repositorio conserva su historia entera. Lo que se ha tomado de otros está en [`NOTICE`](NOTICE).

## Cambios de la 1.0.3

- Al ampliar, las franjas de una página comparten la información sobre qué partes del contenido se pueden saltar.
- En los trazos gruesos, el lector recorta las esquinas interiores cuando hay espacio y calcula en una pasada dónde se solapan los bordes.
- Si dos imágenes opacas tienen recortes que encajan dentro de un píxel, el color del píxel se reparte entre las dos.
- Mejoran los recortes de figuras, las líneas finas, los extremos redondos y las copias de grupos con transparencias.
  Para estas copias anidadas se usan hasta 32 × 32 muestras por píxel, con un límite para la página entera.

## Qué cambia respecto a goPDF 0.1.10

**Más trabajo repartido entre los núcleos**

- Un flujo Deflate de cientos de MB se descomprime a la vez, aunque sea un solo bloque.
- Los rellenos de miles de aristas que se cruzan se reparten por franjas.
- Las teselas y los componentes de una imagen JPEG 2000 se reconstruyen a la vez.
- Los contenidos largos se leen por trozos desde medio MB, y las bandas de una página empiezan todas juntas.
- Las rondas modulares de las funciones PostScript van en enteros de 16 bits.

**Fallos corregidos**

Más de trescientos, encontrados comparando con otros lectores y con la norma en PDFs generados para eso. Traen más de 350
pruebas nuevas. Los más frecuentes:

- **Fuentes**: TrueType, CFF, Type 1 y CID con tablas raras o dañadas, CMap de Adobe, letra vertical y anchos que faltan.
- **Color**: ICC, DeviceN, Lab, espacios por defecto y funciones de transferencia.
- **Imágenes**: JPEG, JPEG 2000, CCITT, JBIG2 y sus máscaras.
- **Transparencia**: grupos, máscaras suaves y modos de fusión, también con el contenido partido en trozos.
- **Trazos y recortes**: guiones, esquinas, bordes de recortes encadenados, rellenos que además recortan y letras que recortan.
- **Ficheros dañados**: índices rotos, objetos repetidos, cifrados mal escritos y flujos sin final.

## Compilar y usar

Hace falta Go 1.27 o posterior.

```sh
go build -o bin/pugarte7pdf ./cmd/pugarte7pdf
bin/pugarte7pdf FICHERO.pdf LADO_PX PREFIJO PAGINA [PAGINA...]
```

Abre el PDF una vez y dibuja cada página pedida, con el lado mayor a `LADO_PX`, en `PREFIJO_pN.ppm`. Por la salida
estándar va una línea JSON por paso (`motor`, `abrir`, `pagina`). Un error en una página sale en su línea y no tumba el
proceso.

## Cómo está organizado

- **`pdf/`**: el documento. Índice, objetos, árbol de páginas, filtros, cifrado y el Deflate en paralelo.
- **`render/`**: el dibujo. Intérprete, rasterizador, recortes, transparencia, sombreados, patrones, imágenes, fuentes y el
  compilador de funciones PostScript a código ARM64.
- **`jpx/`**, **`jbig2/`** y **`mq/`**: JPEG 2000, JBIG2 y el decodificador aritmético que comparten.
- **`cmd/pugarte7pdf/`**: el binario. `default.pgo` es un perfil de ejecución que `go build` usa solo.
- **`herramientas/`**: scripts en Python para medir y comparar dibujos.

## Juego limpio

Nada reconoce los PDFs de la arena, su semilla ni la forma en que los escribe `generar.py`. Cada camino rápido comprueba sus
condiciones y, si no se cumplen, sigue el normal. Estas decisiones conviene conocerlas:

- **Piezas mucho más finas que un píxel.** Si un relleno está hecho de piezas así y se pisan entre sí, la cobertura de cada
  píxel es una estimación: se mide por zonas cuánto se pisan. Las piezas grandes que van mezcladas se dibujan aparte, exactas.
- **Guiones mucho más finos que un píxel.** La línea se pinta continua, con la tinta de la parte visible del patrón.
- **Patrones dentro de patrones.** Un patrón relleno con otros no se dibuja celda a celda: el color se busca en 16 × 16 puntos de cada
  píxel, bajando de patrón en patrón, y una celda con menos de cuatro puntos por lado da su color medio. Solo vale para celdas
  hechas de formas opacas; las demás se dibujan enteras.
- **Bucles que se repiten.** Al evaluar una función PostScript, un píxel deja de iterar antes de tiempo solo si su estado se
  repite bit a bit.

## Pruebas

```sh
go test ./...
```

## Cómo se hizo

Con la ayuda de Claude, de Anthropic, y de Codex, de OpenAI.

## Licencia

MIT (ver [`LICENSE`](LICENSE)). Las tablas de Adobe y los módulos de Go que usa son BSD de tres cláusulas; sus licencias están
en [`LICENSES`](LICENSES).
