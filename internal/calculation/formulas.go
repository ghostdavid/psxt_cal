package calculation

// 本地计算公式（单位：dB）。只需修改引号内的公式，保存后重新构建。
const (
	PSFEXT = "10*log10(psum(pow(10,FEXT_dB/10)))"
	PSNEXT = "10*log10(psum(pow(10,NEXT_dB/10)))"
	PSXT   = "10*log10(psum(pow(10,FEXT_dB/10)) + psum(pow(10,NEXT_dB/10)))"
)

// FEXT_dB、NEXT_dB：同一频点下，各路远端、近端串扰的 dB 值。
// pow(10,x/10)：把一路的 x dB 转成线性功率。psum：对该组所有路求和。
// 10*log10(P)：把合计功率 P 换回 dB。

// 每路串扰 = 20*log10(|耦合量|)。p 表示正端，n 表示负端。
// S 的第一个下标是受害端，第二个是攻击端，例如 Spn = S[受害+, 攻击−]。
const (
	单端耦合 = "S"
	差分耦合 = "0.5*(Spp - Spn - Snp + Snn)"
)
