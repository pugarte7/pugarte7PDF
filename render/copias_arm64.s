#include "textflag.h"

// The arithmetic of filaPuntos when the points come from a copiaPuntos (see entre and sobrePunto, which do the same in Go), and how
// one is filled and averaged.
// Written by herramientas/nucleos/nucleo.py from copias.c: change that one.

// func copiaNormalN(f *filaPuntos)
TEXT ·copiaNormalN(SB), NOSPLIT, $0-8
	MOVD f+0(FP), R0
	WORD $0xA9402408 // ldp x8, x9, [x0]
	WORD $0xA9412C0A // ldp x10, x11, [x0, #0x10]
	WORD $0xA942340C // ldp x12, x13, [x0, #0x20]
	WORD $0xA9433C0E // ldp x14, x15, [x0, #0x30]
	WORD $0xF9402010 // ldr x16, [x0, #0x40]
	WORD $0xF9403011 // ldr x17, [x0, #0x60]
	WORD $0xBD404800 // ldr s0, [x0, #0x48]
	WORD $0x52805FE0 // mov w0, #0x2ff
	WORD $0x72A96FA0 // movk w0, #0x4b7d, lsl #16
	WORD $0x1E270001 // fmov s1, w0
	WORD $0xD37EF600 // lsl x0, x16, #2
	WORD $0x52801FE1 // mov w1, #0xff
	WORD $0x1E211800 // fdiv s0, s0, s1
	WORD $0x4F03F601 // fmov.4s v1, #1.00000000
	WORD $0xD360FDA2 // lsr x2, x13, #32
	WORD $0x9B107C42 // mul x2, x2, x16
	WORD $0x8B020922 // add x2, x9, x2, lsl #2
	WORD $0xD360FD83 // lsr x3, x12, #32
	WORD $0x8B030842 // add x2, x2, x3, lsl #2
	WORD $0xD358FD83 // lsr x3, x12, #24
	WORD $0x0A110063 // and w3, w3, w17
	WORD $0x0A4D6224 // and w4, w17, w13, lsr #24
	WORD $0x2A2403E5 // mvn w5, w4
	WORD $0x0E010CA2 // dup.8b v2, w5
	WORD $0xFC606843 // ldr d3, [x2, x0]
	WORD $0x0E010C84 // dup.8b v4, w4
	WORD $0xFD400045 // ldr d5, [x2]
	WORD $0x2E24C063 // umull.8h v3, v3, v4
	WORD $0x2E2280A3 // umlal.8h v3, v5, v2
	WORD $0x0A230022 // bic w2, w1, w3
	WORD $0x0E020C42 // dup.4h v2, w2
	WORD $0x2E62C062 // umull.4s v2, v3, v2
	WORD $0x12001C62 // and w2, w3, #0xff
	WORD $0x4E020C44 // dup.8h v4, w2
	WORD $0x6E648062 // umlal2.4s v2, v3, v4
	WORD $0x6E21D842 // ucvtf.4s v2, v2
	WORD $0x8B0E018C // add x12, x12, x14
	WORD $0x8B0F01AD // add x13, x13, x15
	WORD $0xBC404543 // ldr s3, [x10], #0x4
	WORD $0x1E230803 // fmul s3, s0, s3
	WORD $0x4F839042 // fmul.4s v2, v2, v3[0]
	WORD $0x3DC00103 // ldr q3, [x8]
	WORD $0x4EA2D424 // fsub.4s v4, v1, v2
	WORD $0x4FA41862 // fmla.4s v2, v3, v4[3]
	WORD $0x3C810502 // str q2, [x8], #0x10
	WORD $0xF100056B // subs x11, x11, #0x1
	WORD $0x54FFFC01 // b.ne -128
	RET

// func copiaMultiplyN(f *filaPuntos)
TEXT ·copiaMultiplyN(SB), NOSPLIT, $0-8
	MOVD f+0(FP), R0
	WORD $0xA9402408 // ldp x8, x9, [x0]
	WORD $0xA9412C0A // ldp x10, x11, [x0, #0x10]
	WORD $0xA942340C // ldp x12, x13, [x0, #0x20]
	WORD $0xA9433C0E // ldp x14, x15, [x0, #0x30]
	WORD $0xF9402010 // ldr x16, [x0, #0x40]
	WORD $0xF9403011 // ldr x17, [x0, #0x60]
	WORD $0xBD404800 // ldr s0, [x0, #0x48]
	WORD $0x52805FE0 // mov w0, #0x2ff
	WORD $0x72A96FA0 // movk w0, #0x4b7d, lsl #16
	WORD $0x1E270001 // fmov s1, w0
	WORD $0xD37EF600 // lsl x0, x16, #2
	WORD $0x52801FE1 // mov w1, #0xff
	WORD $0x1E211800 // fdiv s0, s0, s1
	WORD $0x4F03F601 // fmov.4s v1, #1.00000000
	WORD $0xD360FDA2 // lsr x2, x13, #32
	WORD $0x9B107C42 // mul x2, x2, x16
	WORD $0x8B020922 // add x2, x9, x2, lsl #2
	WORD $0xD360FD83 // lsr x3, x12, #32
	WORD $0x8B030842 // add x2, x2, x3, lsl #2
	WORD $0xD358FD83 // lsr x3, x12, #24
	WORD $0x0A110063 // and w3, w3, w17
	WORD $0x0A4D6224 // and w4, w17, w13, lsr #24
	WORD $0xFD400042 // ldr d2, [x2]
	WORD $0x2A2403E5 // mvn w5, w4
	WORD $0x0E010CA3 // dup.8b v3, w5
	WORD $0xFC606844 // ldr d4, [x2, x0]
	WORD $0x0E010C85 // dup.8b v5, w4
	WORD $0x2E25C084 // umull.8h v4, v4, v5
	WORD $0x0A230022 // bic w2, w1, w3
	WORD $0x0E020C45 // dup.4h v5, w2
	WORD $0x2E238044 // umlal.8h v4, v2, v3
	WORD $0x2E65C082 // umull.4s v2, v4, v5
	WORD $0x12001C62 // and w2, w3, #0xff
	WORD $0x4E020C43 // dup.8h v3, w2
	WORD $0x6E638082 // umlal2.4s v2, v4, v3
	WORD $0x6E21D842 // ucvtf.4s v2, v2
	WORD $0x8B0E018C // add x12, x12, x14
	WORD $0x8B0F01AD // add x13, x13, x15
	WORD $0xBC404543 // ldr s3, [x10], #0x4
	WORD $0x1E230803 // fmul s3, s0, s3
	WORD $0x4F839042 // fmul.4s v2, v2, v3[0]
	WORD $0x3DC00103 // ldr q3, [x8]
	WORD $0x4EA3D424 // fsub.4s v4, v1, v3
	WORD $0x4EA2D425 // fsub.4s v5, v1, v2
	WORD $0x4E1C04A5 // dup.4s v5, v5[3]
	WORD $0x4FA49844 // fmul.4s v4, v2, v4[3]
	WORD $0x4E25D442 // fadd.4s v2, v2, v5
	WORD $0x4E23CC44 // fmla.4s v4, v2, v3
	WORD $0x3C810504 // str q4, [x8], #0x10
	WORD $0xF100056B // subs x11, x11, #0x1
	WORD $0x54FFFB81 // b.ne -144
	RET

// func copiaScreenN(f *filaPuntos)
TEXT ·copiaScreenN(SB), NOSPLIT, $0-8
	MOVD f+0(FP), R0
	WORD $0xA9402408 // ldp x8, x9, [x0]
	WORD $0xA9412C0A // ldp x10, x11, [x0, #0x10]
	WORD $0xA942340C // ldp x12, x13, [x0, #0x20]
	WORD $0xA9433C0E // ldp x14, x15, [x0, #0x30]
	WORD $0xF9402010 // ldr x16, [x0, #0x40]
	WORD $0xF9403011 // ldr x17, [x0, #0x60]
	WORD $0xBD404800 // ldr s0, [x0, #0x48]
	WORD $0x52805FE0 // mov w0, #0x2ff
	WORD $0x72A96FA0 // movk w0, #0x4b7d, lsl #16
	WORD $0x1E270001 // fmov s1, w0
	WORD $0xD37EF600 // lsl x0, x16, #2
	WORD $0x52801FE1 // mov w1, #0xff
	WORD $0x1E211800 // fdiv s0, s0, s1
	WORD $0xD360FDA2 // lsr x2, x13, #32
	WORD $0x9B107C42 // mul x2, x2, x16
	WORD $0x8B020922 // add x2, x9, x2, lsl #2
	WORD $0xD360FD83 // lsr x3, x12, #32
	WORD $0x8B030842 // add x2, x2, x3, lsl #2
	WORD $0xD358FD83 // lsr x3, x12, #24
	WORD $0x0A110063 // and w3, w3, w17
	WORD $0x0A4D6224 // and w4, w17, w13, lsr #24
	WORD $0x2A2403E5 // mvn w5, w4
	WORD $0x0E010CA1 // dup.8b v1, w5
	WORD $0xFC606842 // ldr d2, [x2, x0]
	WORD $0x0E010C83 // dup.8b v3, w4
	WORD $0xFD400044 // ldr d4, [x2]
	WORD $0x2E23C042 // umull.8h v2, v2, v3
	WORD $0x2E218082 // umlal.8h v2, v4, v1
	WORD $0x0A230022 // bic w2, w1, w3
	WORD $0x0E020C41 // dup.4h v1, w2
	WORD $0x2E61C041 // umull.4s v1, v2, v1
	WORD $0x12001C62 // and w2, w3, #0xff
	WORD $0x4E020C43 // dup.8h v3, w2
	WORD $0x6E638041 // umlal2.4s v1, v2, v3
	WORD $0x6E21D821 // ucvtf.4s v1, v1
	WORD $0x8B0E018C // add x12, x12, x14
	WORD $0x8B0F01AD // add x13, x13, x15
	WORD $0xBC404542 // ldr s2, [x10], #0x4
	WORD $0x1E220802 // fmul s2, s0, s2
	WORD $0x4F829021 // fmul.4s v1, v1, v2[0]
	WORD $0x3DC00102 // ldr q2, [x8]
	WORD $0x4E21D443 // fadd.4s v3, v2, v1
	WORD $0x4EA2CC23 // fmls.4s v3, v1, v2
	WORD $0x3C810503 // str q3, [x8], #0x10
	WORD $0xF100056B // subs x11, x11, #0x1
	WORD $0x54FFFC01 // b.ne -128
	RET

// func copiaDifferenceN(f *filaPuntos)
TEXT ·copiaDifferenceN(SB), NOSPLIT, $0-8
	MOVD f+0(FP), R0
	WORD $0xA9402408 // ldp x8, x9, [x0]
	WORD $0xA9412C0A // ldp x10, x11, [x0, #0x10]
	WORD $0xA942340C // ldp x12, x13, [x0, #0x20]
	WORD $0xA9433C0E // ldp x14, x15, [x0, #0x30]
	WORD $0xF9402010 // ldr x16, [x0, #0x40]
	WORD $0xF9403011 // ldr x17, [x0, #0x60]
	WORD $0xBD404800 // ldr s0, [x0, #0x48]
	WORD $0x52805FE0 // mov w0, #0x2ff
	WORD $0x72A96FA0 // movk w0, #0x4b7d, lsl #16
	WORD $0x1E270001 // fmov s1, w0
	WORD $0xD37EF600 // lsl x0, x16, #2
	WORD $0x52801FE1 // mov w1, #0xff
	WORD $0x1E211800 // fdiv s0, s0, s1
	WORD $0x6F00E401 // movi.2d v1, #0000000000000000
	WORD $0xD360FDA2 // lsr x2, x13, #32
	WORD $0x9B107C42 // mul x2, x2, x16
	WORD $0x8B020922 // add x2, x9, x2, lsl #2
	WORD $0xD360FD83 // lsr x3, x12, #32
	WORD $0x8B030842 // add x2, x2, x3, lsl #2
	WORD $0xD358FD83 // lsr x3, x12, #24
	WORD $0x0A110063 // and w3, w3, w17
	WORD $0x0A4D6224 // and w4, w17, w13, lsr #24
	WORD $0xFD400042 // ldr d2, [x2]
	WORD $0x2A2403E5 // mvn w5, w4
	WORD $0x0E010CA3 // dup.8b v3, w5
	WORD $0xFC606844 // ldr d4, [x2, x0]
	WORD $0x0E010C85 // dup.8b v5, w4
	WORD $0x2E25C084 // umull.8h v4, v4, v5
	WORD $0x2E238044 // umlal.8h v4, v2, v3
	WORD $0x0A230022 // bic w2, w1, w3
	WORD $0x0E020C42 // dup.4h v2, w2
	WORD $0x2E62C082 // umull.4s v2, v4, v2
	WORD $0x12001C62 // and w2, w3, #0xff
	WORD $0x4E020C43 // dup.8h v3, w2
	WORD $0x6E638082 // umlal2.4s v2, v4, v3
	WORD $0x6E21D842 // ucvtf.4s v2, v2
	WORD $0x8B0E018C // add x12, x12, x14
	WORD $0x8B0F01AD // add x13, x13, x15
	WORD $0xBC404543 // ldr s3, [x10], #0x4
	WORD $0x1E230803 // fmul s3, s0, s3
	WORD $0x4F839042 // fmul.4s v2, v2, v3[0]
	WORD $0x3DC00103 // ldr q3, [x8]
	WORD $0x4FA29864 // fmul.4s v4, v3, v2[3]
	WORD $0x4FA39845 // fmul.4s v5, v2, v3[3]
	WORD $0x4EA5F484 // fmin.4s v4, v4, v5
	WORD $0x4EA41C85 // mov.16b v5, v4
	WORD $0x6E1C0425 // mov.s v5[3], v1[0]
	WORD $0x4E22D462 // fadd.4s v2, v3, v2
	WORD $0x4E25D483 // fadd.4s v3, v4, v5
	WORD $0x4EA3D442 // fsub.4s v2, v2, v3
	WORD $0x3C810502 // str q2, [x8], #0x10
	WORD $0xF100056B // subs x11, x11, #0x1
	WORD $0x54FFFB41 // b.ne -152
	RET

// func copiaLuminosityN(f *filaPuntos)
TEXT ·copiaLuminosityN(SB), NOSPLIT, $0-8
	MOVD f+0(FP), R0
	WORD $0xA9402408 // ldp x8, x9, [x0]
	WORD $0xA9412C0A // ldp x10, x11, [x0, #0x10]
	WORD $0xA9421404 // ldp x4, x5, [x0, #0x20]
	WORD $0xA943340C // ldp x12, x13, [x0, #0x30]
	WORD $0xF940200E // ldr x14, [x0, #0x40]
	WORD $0xF940300F // ldr x15, [x0, #0x60]
	WORD $0xBD404801 // ldr s1, [x0, #0x48]
	WORD $0x52805FF0 // mov w16, #0x2ff
	WORD $0x72A96FB0 // movk w16, #0x4b7d, lsl #16
	WORD $0x1E270202 // fmov s2, w16
	WORD $0x3CC4C000 // ldur q0, [x0, #0x4c]
	WORD $0xD37FF9B0 // lsl x16, x13, #1
	WORD $0x8B0D0211 // add x17, x16, x13
	WORD $0xD37FF980 // lsl x0, x12, #1
	WORD $0x8B0C0001 // add x1, x0, x12
	WORD $0xD37EF5C2 // lsl x2, x14, #2
	WORD $0x52801FE3 // mov w3, #0xff
	WORD $0x1E221821 // fdiv s1, s1, s2
	WORD $0x4F03F602 // fmov.4s v2, #1.00000000
	WORD $0x4C400903 // ld4.4s { v3, v4, v5, v6 }, [x8]
	WORD $0xD360FCA6 // lsr x6, x5, #32
	WORD $0xD360FC93 // lsr x19, x4, #32
	WORD $0x9B0E7CC6 // mul x6, x6, x14
	WORD $0xD358FC87 // lsr x7, x4, #24
	WORD $0x0A0F00E7 // and w7, w7, w15
	WORD $0x0A4561F4 // and w20, w15, w5, lsr #24
	WORD $0x2A3403F5 // mvn w21, w20
	WORD $0x0E010EA7 // dup.8b v7, w21
	WORD $0x0E010E90 // dup.8b v16, w20
	WORD $0x0A270074 // bic w20, w3, w7
	WORD $0x0E020E91 // dup.4h v17, w20
	WORD $0x8B060934 // add x20, x9, x6, lsl #2
	WORD $0x12001CE6 // and w6, w7, #0xff
	WORD $0x4E020CD2 // dup.8h v18, w6
	WORD $0x8B0C0087 // add x7, x4, x12
	WORD $0x8B0D00A6 // add x6, x5, x13
	WORD $0x8B130A93 // add x19, x20, x19, lsl #2
	WORD $0xD360FCD4 // lsr x20, x6, #32
	WORD $0x9B0E7E94 // mul x20, x20, x14
	WORD $0x8B140934 // add x20, x9, x20, lsl #2
	WORD $0xD360FCF5 // lsr x21, x7, #32
	WORD $0xFC626A73 // ldr d19, [x19, x2]
	WORD $0x8B150A94 // add x20, x20, x21, lsl #2
	WORD $0xD358FCF5 // lsr x21, x7, #24
	WORD $0x0A0F02B5 // and w21, w21, w15
	WORD $0x0A4661F6 // and w22, w15, w6, lsr #24
	WORD $0x2A3603F7 // mvn w23, w22
	WORD $0xFD400274 // ldr d20, [x19]
	WORD $0x0E010EF5 // dup.8b v21, w23
	WORD $0x0E010ED6 // dup.8b v22, w22
	WORD $0xFC626A97 // ldr d23, [x20, x2]
	WORD $0xFD400298 // ldr d24, [x20]
	WORD $0x0A350073 // bic w19, w3, w21
	WORD $0x0E020E79 // dup.4h v25, w19
	WORD $0x12001EB3 // and w19, w21, #0xff
	WORD $0x2E30C270 // umull.8h v16, v19, v16
	WORD $0x4E020E73 // dup.8h v19, w19
	WORD $0x8B040013 // add x19, x0, x4
	WORD $0x8B050214 // add x20, x16, x5
	WORD $0xD360FE95 // lsr x21, x20, #32
	WORD $0x2E36C2F6 // umull.8h v22, v23, v22
	WORD $0x9B0E7EB5 // mul x21, x21, x14
	WORD $0x8B150935 // add x21, x9, x21, lsl #2
	WORD $0xD360FE76 // lsr x22, x19, #32
	WORD $0x8B160AB5 // add x21, x21, x22, lsl #2
	WORD $0xD358FE73 // lsr x19, x19, #24
	WORD $0x2E278290 // umlal.8h v16, v20, v7
	WORD $0x0A0F0273 // and w19, w19, w15
	WORD $0x0A5461F4 // and w20, w15, w20, lsr #24
	WORD $0x2A3403F6 // mvn w22, w20
	WORD $0x0E010EC7 // dup.8b v7, w22
	WORD $0x2E358316 // umlal.8h v22, v24, v21
	WORD $0xFD4002B4 // ldr d20, [x21]
	WORD $0xFC626AB5 // ldr d21, [x21, x2]
	WORD $0x0E010E97 // dup.8b v23, w20
	WORD $0x2E71C211 // umull.4s v17, v16, v17
	WORD $0x2E37C2B5 // umull.8h v21, v21, v23
	WORD $0x2E278295 // umlal.8h v21, v20, v7
	WORD $0x0A330074 // bic w20, w3, w19
	WORD $0x0E020E87 // dup.4h v7, w20
	WORD $0x2E79C2D4 // umull.4s v20, v22, v25
	WORD $0x2E67C2A7 // umull.4s v7, v21, v7
	WORD $0x12001E73 // and w19, w19, #0xff
	WORD $0x4E020E77 // dup.8h v23, w19
	WORD $0x8B040024 // add x4, x1, x4
	WORD $0x6E728211 // umlal2.4s v17, v16, v18
	WORD $0x8B050225 // add x5, x17, x5
	WORD $0xD360FCB3 // lsr x19, x5, #32
	WORD $0x9B0E7E73 // mul x19, x19, x14
	WORD $0x8B130933 // add x19, x9, x19, lsl #2
	WORD $0xD360FC94 // lsr x20, x4, #32
	WORD $0x6E7382D4 // umlal2.4s v20, v22, v19
	WORD $0x8B140A73 // add x19, x19, x20, lsl #2
	WORD $0xD358FC84 // lsr x4, x4, #24
	WORD $0x0A0F0084 // and w4, w4, w15
	WORD $0x0A4561E5 // and w5, w15, w5, lsr #24
	WORD $0xFD400270 // ldr d16, [x19]
	WORD $0x6E7782A7 // umlal2.4s v7, v21, v23
	WORD $0x2A2503F4 // mvn w20, w5
	WORD $0x0E010E92 // dup.8b v18, w20
	WORD $0xFC626A73 // ldr d19, [x19, x2]
	WORD $0x6E21DA31 // ucvtf.4s v17, v17
	WORD $0x0E010CB5 // dup.8b v21, w5
	WORD $0x2E35C273 // umull.8h v19, v19, v21
	WORD $0x2E328213 // umlal.8h v19, v16, v18
	WORD $0x0A240065 // bic w5, w3, w4
	WORD $0x6E21DA90 // ucvtf.4s v16, v20
	WORD $0x0E020CB2 // dup.4h v18, w5
	WORD $0x12001C84 // and w4, w4, #0xff
	WORD $0x4E020C94 // dup.8h v20, w4
	WORD $0x6E21D8E7 // ucvtf.4s v7, v7
	WORD $0x2E72C272 // umull.4s v18, v19, v18
	WORD $0x6E748272 // umlal2.4s v18, v19, v20
	WORD $0x6E21DA52 // ucvtf.4s v18, v18
	WORD $0x3CC10553 // ldr q19, [x10], #0x10
	WORD $0x4F819273 // fmul.4s v19, v19, v1[0]
	WORD $0x4E873A34 // zip1.4s v20, v17, v7
	WORD $0x4E923A15 // zip1.4s v21, v16, v18
	WORD $0x4E877A27 // zip2.4s v7, v17, v7
	WORD $0x4E927A10 // zip2.4s v16, v16, v18
	WORD $0x4E953A91 // zip1.4s v17, v20, v21
	WORD $0x6E31DE76 // fmul.4s v22, v19, v17
	WORD $0x4E957A91 // zip2.4s v17, v20, v21
	WORD $0x6E31DE74 // fmul.4s v20, v19, v17
	WORD $0x4E9038F1 // zip1.4s v17, v7, v16
	WORD $0x6E31DE75 // fmul.4s v21, v19, v17
	WORD $0x4E9078E7 // zip2.4s v7, v7, v16
	WORD $0x6E27DE73 // fmul.4s v19, v19, v7
	WORD $0x4EB3D447 // fsub.4s v7, v2, v19
	WORD $0x4F8092D7 // fmul.4s v23, v22, v0[0]
	WORD $0x4FA01297 // fmla.4s v23, v20, v0[1]
	WORD $0x4F801AB7 // fmla.4s v23, v21, v0[2]
	WORD $0x6E37DCD2 // fmul.4s v18, v6, v23
	WORD $0x6E33DC77 // fmul.4s v23, v3, v19
	WORD $0x6E33DC98 // fmul.4s v24, v4, v19
	WORD $0x6E33DCB9 // fmul.4s v25, v5, v19
	WORD $0x4F8092FA // fmul.4s v26, v23, v0[0]
	WORD $0x4FA0131A // fmla.4s v26, v24, v0[1]
	WORD $0x4F801B3A // fmla.4s v26, v25, v0[2]
	WORD $0x4EBAD6F7 // fsub.4s v23, v23, v26
	WORD $0x4EBAD718 // fsub.4s v24, v24, v26
	WORD $0x4EBAD739 // fsub.4s v25, v25, v26
	WORD $0x4EB8F6FA // fmin.4s v26, v23, v24
	WORD $0x4EB9F75A // fmin.4s v26, v26, v25
	WORD $0x6EA0FB5A // fneg.4s v26, v26
	WORD $0x4E38F6FB // fmax.4s v27, v23, v24
	WORD $0x4E39F77B // fmax.4s v27, v27, v25
	WORD $0x4EB21E5C // mov.16b v28, v18
	WORD $0x6EB2E75D // fcmgt.4s v29, v26, v18
	WORD $0x6E3AFE5A // fdiv.4s v26, v18, v26
	WORD $0x6EFD1C5A // bif.16b v26, v2, v29
	WORD $0x4EB3CCDC // fmls.4s v28, v6, v19
	WORD $0x6E3ADF7B // fmul.4s v27, v27, v26
	WORD $0x4E3BD79D // fadd.4s v29, v28, v27
	WORD $0x4EA0CBBD // fcmgt.4s v29, v29, #0.0
	WORD $0x4EA0CB7E // fcmgt.4s v30, v27, #0.0
	WORD $0x6E205BDE // mvn.16b v30, v30
	WORD $0x4EFD1FDD // orn.16b v29, v30, v29
	WORD $0x6EA0FB9C // fneg.4s v28, v28
	WORD $0x6E3BFF9B // fdiv.4s v27, v28, v27
	WORD $0x6EBD1C5B // bit.16b v27, v2, v29
	WORD $0x6E3BDF5A // fmul.4s v26, v26, v27
	WORD $0x4EB21E50 // mov.16b v16, v18
	WORD $0x4EA6D45B // fsub.4s v27, v2, v6
	WORD $0x4E37CF50 // fmla.4s v16, v26, v23
	WORD $0x4E36CF70 // fmla.4s v16, v27, v22
	WORD $0x4E23CCF0 // fmla.4s v16, v7, v3
	WORD $0x4EB21E51 // mov.16b v17, v18
	WORD $0x4E38CF51 // fmla.4s v17, v26, v24
	WORD $0x4E34CF71 // fmla.4s v17, v27, v20
	WORD $0x4E24CCF1 // fmla.4s v17, v7, v4
	WORD $0x4E39CF52 // fmla.4s v18, v26, v25
	WORD $0x4E35CF72 // fmla.4s v18, v27, v21
	WORD $0x4E25CCF2 // fmla.4s v18, v7, v5
	WORD $0x4E26CCF3 // fmla.4s v19, v7, v6
	WORD $0x4C9F0910 // st4.4s { v16, v17, v18, v19 }, [x8], #64
	WORD $0x8B0C0184 // add x4, x12, x12
	WORD $0x8B0400E4 // add x4, x7, x4
	WORD $0x8B0D01A5 // add x5, x13, x13
	WORD $0x8B0500C5 // add x5, x6, x5
	WORD $0x8B0C0084 // add x4, x4, x12
	WORD $0x8B0D00A5 // add x5, x5, x13
	WORD $0xF100116B // subs x11, x11, #0x4
	WORD $0x54FFEB81 // b.ne -656
	RET

// func guardarPuntosN(d *uint32, s, t *float32, n int)
TEXT ·guardarPuntosN(SB), NOSPLIT, $0-32
	MOVD d+0(FP), R0
	MOVD s+8(FP), R1
	MOVD t+16(FP), R2
	MOVD n+24(FP), R3
	WORD $0xAA0203E8 // mov x8, x2
	WORD $0x4DDFC900 // ld1r.4s { v0 }, [x8], #4
	WORD $0x91002049 // add x9, x2, #0x8
	WORD $0x4D40C901 // ld1r.4s { v1 }, [x8]
	WORD $0x4D40C922 // ld1r.4s { v2 }, [x9]
	WORD $0x91003048 // add x8, x2, #0xc
	WORD $0x4D40C903 // ld1r.4s { v3 }, [x8]
	WORD $0x52A86FE8 // mov w8, #0x437f0000
	WORD $0x4E040D04 // dup.4s v4, w8
	WORD $0xAD401C25 // ldp q5, q7, [x1]
	WORD $0x4EA01C06 // mov.16b v6, v0
	WORD $0x4E25CC86 // fmla.4s v6, v4, v5
	WORD $0x4EA11C25 // mov.16b v5, v1
	WORD $0x4EA21C51 // mov.16b v17, v2
	WORD $0x4E27CC85 // fmla.4s v5, v4, v7
	WORD $0xAD411C30 // ldp q16, q7, [x1, #0x20]
	WORD $0x4E30CC91 // fmla.4s v17, v4, v16
	WORD $0x6EA1B8C6 // fcvtzu.4s v6, v6
	WORD $0x2E6148C6 // uqxtn.4h v6, v6
	WORD $0x6EA1B8A5 // fcvtzu.4s v5, v5
	WORD $0x6E6148A6 // uqxtn2.8h v6, v5
	WORD $0x6EA1BA25 // fcvtzu.4s v5, v17
	WORD $0x2E6148A5 // uqxtn.4h v5, v5
	WORD $0x4EA31C70 // mov.16b v16, v3
	WORD $0x4E27CC90 // fmla.4s v16, v4, v7
	WORD $0x6EA1BA07 // fcvtzu.4s v7, v16
	WORD $0x6E6148E5 // uqxtn2.8h v5, v7
	WORD $0x2E2148C6 // uqxtn.8b v6, v6
	WORD $0x6E2148A6 // uqxtn2.16b v6, v5
	WORD $0x3C810406 // str q6, [x0], #0x10
	WORD $0x91010021 // add x1, x1, #0x40
	WORD $0xF1001063 // subs x3, x3, #0x4
	WORD $0x54FFFD21 // b.ne -92
	RET

// func sumarPuntosN(d, s *float32, n, k int)
TEXT ·sumarPuntosN(SB), NOSPLIT, $0-32
	MOVD d+0(FP), R0
	MOVD s+8(FP), R1
	MOVD n+16(FP), R2
	MOVD k+24(FP), R3
	WORD $0xD37CEC68 // lsl x8, x3, #4
	WORD $0xD2800009 // mov x9, #0x0
	WORD $0x3DC00000 // ldr q0, [x0]
	WORD $0x3CE97821 // ldr q1, [x1, x9, lsl #4]
	WORD $0x4E21D400 // fadd.4s v0, v0, v1
	WORD $0x91000529 // add x9, x9, #0x1
	WORD $0xEB09007F // cmp x3, x9
	WORD $0x54FFFF81 // b.ne -16
	WORD $0x8B080021 // add x1, x1, x8
	WORD $0x3C810400 // str q0, [x0], #0x10
	WORD $0xF1000442 // subs x2, x2, #0x1
	WORD $0x54FFFEC1 // b.ne -40
	RET
