#include "textflag.h"

TEXT ·splitRGB(SB), NOSPLIT, $0-16
	MOVD	pixels+0(FP), R0
	MOVD	channels+8(FP), R1
	VLD3	(R0), [V0.B8, V1.B8, V2.B8]
	VST1	[V0.B8, V1.B8, V2.B8], (R1)
	RET
