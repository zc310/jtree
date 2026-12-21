//go:build !purego

#include "textflag.h"

// Each group of eight lanes contributes one byte of the final mask.
// Pairwise addition packs the disjoint bit weights without carries.
#define PACK(lo, hi, tmp) \
	VAND V2.B16, lo.B16, lo.B16; \
	VAND V2.B16, hi.B16, hi.B16; \
	VADDP hi.B16, lo.B16, tmp.B16; \
	VADDP tmp.B16, tmp.B16, tmp.B16; \
	VADDP tmp.B16, tmp.B16, tmp.B16

TEXT ·structuralMasks(SB), NOSPLIT, $0-20
	MOVD p+0(FP), R0
	VLD1 (R0), [V0.B16, V1.B16]
	MOVD $0x8040201008040201, R1
	VMOV R1, V2.D2
	VMOVI $34, V3.B16
	VMOVI $92, V4.B16
	VMOVI $32, V5.B16
	VMOVI $123, V6.B16
	VMOVI $125, V7.B16

	VCMEQ V3.B16, V0.B16, V8.B16
	VCMEQ V3.B16, V1.B16, V9.B16
	VCMEQ V4.B16, V0.B16, V10.B16
	VCMEQ V4.B16, V1.B16, V11.B16
	// Fold [ and ] into { and } after checking for backslashes.
	VORR V5.B16, V0.B16, V0.B16
	VORR V5.B16, V1.B16, V1.B16
	VCMEQ V6.B16, V0.B16, V12.B16
	VCMEQ V6.B16, V1.B16, V13.B16
	VCMEQ V7.B16, V0.B16, V14.B16
	VCMEQ V7.B16, V1.B16, V15.B16
	VORR V14.B16, V12.B16, V12.B16
	VORR V15.B16, V13.B16, V13.B16
	PACK(V8, V9, V16)
	PACK(V10, V11, V17)
	PACK(V12, V13, V19)
	VMOV V16.S[0], R2
	VMOV V17.S[0], R3
	VMOV V19.S[0], R4
	MOVW R2, quotes+8(FP)
	MOVW R3, escapes+12(FP)
	MOVW R4, brackets+16(FP)
	RET
