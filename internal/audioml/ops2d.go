package audioml

import "math"

// quantizeDynamicInt8 matches ml-lab/audio_ml/models.py bit-for-bit across x86_64 and ARM64.
// Uses explicit division float32(src[i]/scale) to prevent ARM64 reciprocal drift.
func quantizeDynamicInt8(src []float32, dst []int8, n int) float32 {
	var maxAbs float32
	for i := range n {
		v := src[i]
		if v < 0 {
			v = -v
		}
		if v > maxAbs {
			maxAbs = v
		}
	}
	if maxAbs < 1e-8 {
		clear(dst[:n])
		return 0
	}
	scale := maxAbs / 127.0
	for i := range n {
		q := math.Round(float64(float32(src[i] / scale)))
		if q < -127 {
			q = -127
		} else if q > 127 {
			q = 127
		}
		dst[i] = int8(q)
	}
	return scale
}

func applyActivation(v float32, act uint8) float32 {
	if act == actReLU6 {
		if v < 0 {
			return 0
		}
		if v > 6 {
			return 6
		}
	}
	return v
}

func runLinear(dst, src []float32, qBuf []int8, l *czmlLayer) {
	inC := int(l.InChannels)
	outC := int(l.OutChannels)
	sx := quantizeDynamicInt8(src, qBuf, inC)
	for o := range outC {
		wRow := l.Weights[o*inC : (o+1)*inC]
		var acc int32
		for i := range inC {
			acc += int32(wRow[i]) * int32(qBuf[i])
		}
		scale := l.WeightScales[o] * sx
		// Explicit float32 conversion disables ARM64 FMADDS contraction for bit-exact parity.
		dst[o] = applyActivation(float32(float32(acc)*scale)+l.Biases[o], l.Activation)
	}
}

func runLayer2D(dst, src []float32, qBuf []int8, inH, inW int, l *czmlLayer) (int, int) {
	inC := int(l.InChannels)
	outC := int(l.OutChannels)
	sx := quantizeDynamicInt8(src, qBuf, inC*inH*inW)
	k := int(l.KernelSize)
	stride := int(l.Stride)
	pad := k / 2
	outH := (inH+2*pad-k)/stride + 1
	outW := (inW+2*pad-k)/stride + 1

	if l.OpType == opDepthwiseConv2D {
		runDepthwise2D(dst, qBuf, sx, outC, inH, inW, outH, outW, k, stride, pad, l)
		return outH, outW
	}
	if k == 1 && stride == 1 {
		runPointwise2D(dst, qBuf, sx, inC, outC, outH*outW, l)
		return outH, outW
	}
	runConv2D(dst, qBuf, sx, inC, outC, inH, inW, outH, outW, k, stride, pad, l)
	return outH, outW
}

func runDepthwise2D(dst []float32, xq []int8, sx float32, ch, inH, inW, outH, outW, k, stride, pad int, l *czmlLayer) {
	inPlane := inH * inW
	outPlane := outH * outW
	kk := k * k
	for c := range ch {
		wBase := c * kk
		inOff := c * inPlane
		outOff := c * outPlane
		scale := l.WeightScales[c] * sx
		bias := l.Biases[c]
		for oh := range outH {
			ihBase := oh*stride - pad
			for ow := range outW {
				iwBase := ow*stride - pad
				var acc int32
				for kh := range k {
					ih := ihBase + kh
					if ih < 0 || ih >= inH {
						continue
					}
					for kw := range k {
						iw := iwBase + kw
						if iw >= 0 && iw < inW {
							acc += int32(l.Weights[wBase+kh*k+kw]) * int32(xq[inOff+ih*inW+iw])
						}
					}
				}
				dst[outOff+oh*outW+ow] = applyActivation(float32(float32(acc)*scale)+bias, l.Activation)
			}
		}
	}
}

func runConv2D(dst []float32, xq []int8, sx float32, inC, outC, inH, inW, outH, outW, k, stride, pad int, l *czmlLayer) {
	inPlane := inH * inW
	outPlane := outH * outW
	kk := k * k
	wPerOut := inC * kk
	for o := range outC {
		wBase := o * wPerOut
		outOff := o * outPlane
		scale := l.WeightScales[o] * sx
		bias := l.Biases[o]
		for oh := range outH {
			ihBase := oh*stride - pad
			for ow := range outW {
				iwBase := ow*stride - pad
				var acc int32
				for c := range inC {
					inOff := c * inPlane
					wc := wBase + c*kk
					for kh := range k {
						ih := ihBase + kh
						if ih < 0 || ih >= inH {
							continue
						}
						for kw := range k {
							iw := iwBase + kw
							if iw >= 0 && iw < inW {
								acc += int32(l.Weights[wc+kh*k+kw]) * int32(xq[inOff+ih*inW+iw])
							}
						}
					}
				}
				dst[outOff+oh*outW+ow] = applyActivation(float32(float32(acc)*scale)+bias, l.Activation)
			}
		}
	}
}

func runPointwise2D(dst []float32, xq []int8, sx float32, inC, outC, plane int, l *czmlLayer) {
	var acc [1024]int32
	for o := range outC {
		wRow := l.Weights[o*inC : (o+1)*inC]
		scale := l.WeightScales[o] * sx
		bias := l.Biases[o]
		outRow := dst[o*plane : (o+1)*plane]
		clear(acc[:plane])
		for c := range inC {
			w := int32(wRow[c])
			if w == 0 {
				continue
			}
			inRow := xq[c*plane : (c+1)*plane]
			for p, xv := range inRow {
				acc[p] += w * int32(xv)
			}
		}
		for p := range plane {
			outRow[p] = applyActivation(float32(float32(acc[p])*scale)+bias, l.Activation)
		}
	}
}

func globalAvgMaxPool(dst, src []float32, ch, plane int) {
	inv := float32(1.0 / float64(plane))
	for c := range ch {
		row := src[c*plane : (c+1)*plane]
		var sum float32
		maxV := row[0]
		for _, v := range row {
			sum += v
			if v > maxV {
				maxV = v
			}
		}
		dst[c] = sum * inv
		dst[ch+c] = maxV
	}
}

func upsampleNearest2x(dst, src []float32, ch, inH, inW int) (int, int) {
	outH, outW := inH*2, inW*2
	inPlane := inH * inW
	outPlane := outH * outW
	for c := range ch {
		sOff := c * inPlane
		dOff := c * outPlane
		for ih := range inH {
			r0 := dOff + (ih*2)*outW
			r1 := r0 + outW
			sRow := sOff + ih*inW
			for iw := range inW {
				v := src[sRow+iw]
				c0 := iw * 2
				dst[r0+c0] = v
				dst[r0+c0+1] = v
				dst[r1+c0] = v
				dst[r1+c0+1] = v
			}
		}
	}
	return outH, outW
}

func softmaxTemperature(dst, logits []float32, n int, temp float32) (int, float32) {
	if temp <= 0 {
		temp = 1
	}
	maxL := logits[0] / temp
	for i := 1; i < n; i++ {
		if v := logits[i] / temp; v > maxL {
			maxL = v
		}
	}
	var sum float64
	for i := range n {
		e := math.Exp(float64(logits[i]/temp - maxL))
		dst[i] = float32(e)
		sum += e
	}
	bestIdx := 0
	bestProb := float32(0)
	inv := float32(1.0 / max(sum, 1e-12))
	for i := range n {
		p := dst[i] * inv
		dst[i] = p
		if p > bestProb {
			bestProb = p
			bestIdx = i
		}
	}
	return bestIdx, bestProb
}

func l2Normalize(dst, src []float32, n int) {
	var sumSq float64
	for i := range n {
		sumSq += float64(src[i]) * float64(src[i])
	}
	norm := math.Sqrt(sumSq)
	if norm <= 1e-8 {
		clear(dst[:n])
		return
	}
	fNorm := float32(norm)
	for i := range n {
		dst[i] = src[i] / fNorm
	}
}
