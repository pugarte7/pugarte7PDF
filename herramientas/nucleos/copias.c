// The arithmetic of filaPuntos when the points come from a copiaPuntos (see entre and sobrePunto, which do the same in Go), and how
// one is filled and averaged.
#include <arm_neon.h>
#include <stdint.h>

typedef struct {
	float *d;
	const uint32_t *s;
	const float *mk;
	int64_t n, u, v, du, dv, sw;
	float alfa, luz[4];
	int64_t mezcla;
} fila;

// The colour between the four points around (u, v), times 255³. With m = 0, that of the first one.
static inline __attribute__((always_inline)) float32x4_t entre(const uint32_t *s, int64_t sw, uint64_t u, uint64_t v, int64_t m) {
	s += (v >> 32) * sw + (u >> 32);
	uint8_t x = (uint32_t)u >> 24 & m, y = (uint32_t)v >> 24 & m;
	uint16x8_t r = vmlal_u8(vmull_u8(vld1_u8((const uint8_t *)s), vdup_n_u8(~y)), vld1_u8((const uint8_t *)(s + sw)), vdup_n_u8(y));
	return vcvtq_f32_u32(vmlal_high_n_u16(vmull_n_u16(vget_low_u16(r), (uint8_t)~x), r, x));
}

// One point per vector.
//go copiaNormalN(f *filaPuntos)
//go copiaMultiplyN(f *filaPuntos)
//go copiaScreenN(f *filaPuntos)
//go copiaDifferenceN(f *filaPuntos)
#define UNO(name, body) \
	void name(fila *f) { \
		float *d = f->d; const uint32_t *s = f->s; const float *mk = f->mk; \
		int64_t n = f->n, u = f->u, v = f->v, du = f->du, dv = f->dv, sw = f->sw, m = f->mezcla; \
		float al = f->alfa / (255 * 255 * 255); const float32x4_t one = vdupq_n_f32(1); (void)one; \
		do { \
			float32x4_t c = entre(s, sw, u, v, m); \
			u += du; v += dv; \
			c = vmulq_n_f32(c, *mk++ * al); \
			float32x4_t D = vld1q_f32(d); \
			body \
			vst1q_f32(d, D); d += 4; \
		} while (--n); \
	}

UNO(copiaNormalN, D = vfmaq_f32(c, D, vsubq_f32(one, vdupq_laneq_f32(c, 3)));)
UNO(copiaMultiplyN,
	float32x4_t p = vsubq_f32(one, D);
	D = vfmaq_f32(vmulq_laneq_f32(c, p, 3), D, vaddq_f32(vsubq_f32(one, vdupq_laneq_f32(c, 3)), c));)
UNO(copiaScreenN, D = vfmsq_f32(vaddq_f32(D, c), D, c);)
UNO(copiaDifferenceN,
	float32x4_t t = vminq_f32(vmulq_laneq_f32(D, c, 3), vmulq_laneq_f32(c, D, 3));
	D = vsubq_f32(vaddq_f32(D, c), vaddq_f32(t, vsetq_lane_f32(0, t, 3)));)

// Four points at a time, one vector per channel. n, a multiple of four.
//go copiaLuminosityN(f *filaPuntos)
#define LUM(x, y, z) vfmaq_laneq_f32(vfmaq_laneq_f32(vmulq_laneq_f32(x, w, 0), y, w, 1), z, w, 2)
void copiaLuminosityN(fila *f) {
	float *d = f->d; const uint32_t *s = f->s; const float *mk = f->mk;
	int64_t n = f->n, u = f->u, v = f->v, du = f->du, dv = f->dv, sw = f->sw, m = f->mezcla;
	float al = f->alfa / (255 * 255 * 255);
	const float32x4_t one = vdupq_n_f32(1), w = vld1q_f32(f->luz);
	do {
		float32x4_t c0 = entre(s, sw, u, v, m); u += du; v += dv;
		float32x4_t c1 = entre(s, sw, u, v, m); u += du; v += dv;
		float32x4_t c2 = entre(s, sw, u, v, m); u += du; v += dv;
		float32x4_t c3 = entre(s, sw, u, v, m); u += du; v += dv;
		float32x4_t k = vmulq_n_f32(vld1q_f32(mk), al);
		mk += 4;
		float32x4_t e0 = vzip1q_f32(c0, c2), e1 = vzip1q_f32(c1, c3), e2 = vzip2q_f32(c0, c2), e3 = vzip2q_f32(c1, c3);
		float32x4_t r = vmulq_f32(vzip1q_f32(e0, e1), k), g = vmulq_f32(vzip2q_f32(e0, e1), k), b = vmulq_f32(vzip1q_f32(e2, e3), k), a = vmulq_f32(vzip2q_f32(e2, e3), k);
		float32x4x4_t D = vld4q_f32(d);
		float32x4_t ab = D.val[3], q = vsubq_f32(one, a), p = vsubq_f32(one, ab);
		// The backdrop's colour with the source's luminosity l, all times a·ab.
		float32x4_t l = vmulq_f32(LUM(r, g, b), ab);
		float32x4_t x = vmulq_f32(D.val[0], a), y = vmulq_f32(D.val[1], a), z = vmulq_f32(D.val[2], a), t = LUM(x, y, z);
		x = vsubq_f32(x, t); y = vsubq_f32(y, t); z = vsubq_f32(z, t);
		// How much the distances to l have to shrink so that no channel goes below 0 or above a·ab.
		float32x4_t lo = vnegq_f32(vminq_f32(vminq_f32(x, y), z)), hi = vmaxq_f32(vmaxq_f32(x, y), z), top = vfmsq_f32(l, a, ab);
		float32x4_t e = vbslq_f32(vcgtq_f32(lo, l), vdivq_f32(l, lo), one);
		hi = vmulq_f32(hi, e);
		uint32x4_t over = vandq_u32(vcgtq_f32(vaddq_f32(hi, top), vdupq_n_f32(0)), vcgtq_f32(hi, vdupq_n_f32(0)));
		e = vmulq_f32(e, vbslq_f32(over, vdivq_f32(vnegq_f32(top), hi), one));
		D.val[0] = vfmaq_f32(vfmaq_f32(vfmaq_f32(l, x, e), r, p), D.val[0], q);
		D.val[1] = vfmaq_f32(vfmaq_f32(vfmaq_f32(l, y, e), g, p), D.val[1], q);
		D.val[2] = vfmaq_f32(vfmaq_f32(vfmaq_f32(l, z, e), b, p), D.val[2], q);
		D.val[3] = vfmaq_f32(a, ab, q);
		vst4q_f32(d, D);
		d += 16;
	} while (n -= 4);
}

// guardarPuntosN: n colours of s, a multiple of four, as bytes: each point is rounded up from its own fraction on, t.
//go guardarPuntosN(d *uint32, s, t *float32, n int)
void guardarPuntosN(uint32_t *d, const float *s, const float *t, int64_t n) {
	float32x4_t t0 = vld1q_dup_f32(t), t1 = vld1q_dup_f32(t + 1), t2 = vld1q_dup_f32(t + 2), t3 = vld1q_dup_f32(t + 3);
	float32x4_t k = vdupq_n_f32(255);
	do {
		uint16x8_t a = vcombine_u16(vqmovn_u32(vcvtq_u32_f32(vfmaq_f32(t0, vld1q_f32(s), k))), vqmovn_u32(vcvtq_u32_f32(vfmaq_f32(t1, vld1q_f32(s + 4), k))));
		uint16x8_t b = vcombine_u16(vqmovn_u32(vcvtq_u32_f32(vfmaq_f32(t2, vld1q_f32(s + 8), k))), vqmovn_u32(vcvtq_u32_f32(vfmaq_f32(t3, vld1q_f32(s + 12), k))));
		vst1q_u8((uint8_t *)d, vcombine_u8(vqmovn_u16(a), vqmovn_u16(b)));
		d += 4; s += 16;
	} while (n -= 4);
}

// sumarPuntosN adds to each of the n vectors of d the next k of s.
//go sumarPuntosN(d, s *float32, n, k int)
void sumarPuntosN(float *d, const float *s, int64_t n, int64_t k) {
	do {
		float32x4_t t = vld1q_f32(d);
		int64_t i = k;
		do { t = vaddq_f32(t, vld1q_f32(s)); s += 4; } while (--i);
		vst1q_f32(d, t); d += 4;
	} while (--n);
}
