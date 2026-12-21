//go:build !purego

#include "textflag.h"

// SSE2 is available on every amd64 target. Fold bit 5 so [ and {,
// and ] and }, compare equal. Backslashes are detected before folding.
TEXT ·structuralMasks(SB), NOSPLIT, $0-20
	MOVQ p+0(FP), AX
	MOVOU (AX), X0
	MOVOU 16(AX), X1

#define MATCH(value, dst) \
	MOVL $value, CX; \
	MOVD CX, X2; \
	PSHUFL $0, X2, X2; \
	MOVO X2, X3; \
	PCMPEQB X0, X2; \
	PCMPEQB X1, X3; \
	PMOVMSKB X2, dst; \
	PMOVMSKB X3, CX; \
	SHLL $16, CX; \
	ORL CX, dst

	MATCH(0x22222222, DX)
	MOVL DX, quotes+8(FP)
	MATCH(0x5c5c5c5c, DX)
	MOVL DX, escapes+12(FP)
	MOVL $0x20202020, CX
	MOVD CX, X2
	PSHUFL $0, X2, X2
	POR X2, X0
	POR X2, X1
	MATCH(0x7b7b7b7b, DX)
	MATCH(0x7d7d7d7d, AX)
	ORL AX, DX
	MOVL DX, brackets+16(FP)
	RET
