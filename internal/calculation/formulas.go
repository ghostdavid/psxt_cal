package calculation

import "math"

// 软件自计算绘制：每个频点分别对 FEXT、NEXT 各组攻击端口求 P = Σ|Cᵢ|²。
// 两组先在线性功率域相加，再换算为 dB；零功率对应 −∞ dB。
func localCurvesDB(fext, next []complex128, mode Mode) [3]float64 {
	far := powerSum(fext, mode)
	near := powerSum(next, mode)

	psfext := 10 * math.Log10(far)
	psnext := 10 * math.Log10(near)
	psxt := 10 * math.Log10(far+near)
	return [3]float64{psfext, psnext, psxt}
}

// S[受害端口, 攻击端口]。单端每路一个复数，差分每路按 ++、+−、−+、−− 排列。
func powerSum(values []complex128, mode Mode) float64 {
	var sum float64
	for len(values) > 0 {
		var coupling complex128
		if mode == Differential {
			sPP, sPN, sNP, sNN := values[0], values[1], values[2], values[3]
			coupling = 0.5 * (sPP - sPN - sNP + sNN)
			values = values[4:]
		} else {
			coupling = values[0]
			values = values[1:]
		}
		re, im := real(coupling), imag(coupling)
		sum += re*re + im*im
	}
	return sum
}
