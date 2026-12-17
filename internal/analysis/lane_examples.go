package analysis

import (
	"fmt"
	"math/bits"
	"strconv"
)

// Transfers reuse lane identities on both rows. Two operands naming the
// same register must agree even if the diagram gives them different colors.
func (f *LaneFlow) transferExample() {
	f.Example = make(map[Lane]string)
	for k, g := range f.Inputs {
		first := k
		for j := range k {
			if f.Inputs[j].Name == g.Name {
				first = j
				break
			}
		}
		for _, lane := range g.Lanes {
			stream := lane.Stream
			if len(f.Inputs) > 1 {
				stream = first
			}
			value := 10 + stream*max(10, f.BlockBytes) + lane.Index
			if f.BlockBytes > 0 {
				f.Example[lane] = fmt.Sprintf("%d…%d", value, value+f.BlockBytes-1)
			} else {
				f.Example[lane] = strconv.Itoa(value)
			}
		}
	}
}

// Use small positive values that are exact in integer and floating-point
// lanes. Keep examples independent of the text used to draw expressions.
func (f *LaneFlow) arithmeticExample(symbol string, maskResult bool) {
	if symbol == "join" || len(f.Inputs) == 0 {
		return
	}
	example := make(map[Lane]string)
	for j, r := range f.Results {
		x := 8 + 4*j
		y := 2 + j
		if symbol == "×" {
			x = 4 + 2*j
		}
		if symbol == "/" {
			x = y * (j + 2)
		}
		if symbol == "sqrt" {
			x = (j + 2) * (j + 2)
		}
		if (symbol == "=" || symbol == ">") && j%2 == 0 || len(f.Inputs) == 2 && f.Inputs[0].Name == f.Inputs[1].Name {
			y = x
		}
		example[r.Sources[0]] = strconv.Itoa(x)
		if len(r.Sources) > 1 {
			example[r.Sources[1]] = strconv.Itoa(y)
		}
		var result int
		switch symbol {
		case "+":
			result = x + y
		case "−":
			result = x - y
		case "×":
			result = x * y
		case "/":
			result = x / y
		case "^":
			result = x ^ y
		case "&":
			result = x & y
		case "|":
			result = x | y
		case "min":
			result = min(x, y)
		case "max":
			result = max(x, y)
		case "pop":
			result = bits.OnesCount(uint(x))
		case "sqrt":
			result = j + 2
		case "=", ">":
			if symbol == "=" && x == y || symbol == ">" && x > y {
				if maskResult {
					result = 1
				} else {
					result = -1
				}
			}
		default:
			return
		}
		value := strconv.Itoa(result)
		if result == -1 {
			value = "all 1s"
		}
		example[f.Outputs[0].Lanes[j]] = value
	}
	f.Example = example
}

func (f *LaneFlow) sumExample() {
	f.Example = make(map[Lane]string)
	for i, r := range f.Results {
		sum := 0
		for _, lane := range r.Sources {
			x := lane.Index + 1
			if lane.Stream > 0 && f.Inputs[0].Name != f.Inputs[lane.Stream].Name {
				x += 4
			}
			f.Example[lane] = strconv.Itoa(x)
			sum += x
		}
		f.Example[f.Outputs[0].Lanes[i]] = strconv.Itoa(sum)
	}
}
