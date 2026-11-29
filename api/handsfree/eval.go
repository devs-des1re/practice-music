package handsfree

import (
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"
)

const maxTextValue = 1000

func Truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0 && !math.IsNaN(x)
	case string:
		return x != ""
	}
	return false
}

func AsNumber(v any) float64 {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0
		}
		return x
	case bool:
		if x {
			return 1
		}
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
			return n
		}
	}
	return 0
}

func AsText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e12 {
			return strconv.FormatFloat(x, 'f', 0, 64)
		}
		return strconv.FormatFloat(math.Round(x*100)/100, 'f', -1, 64)
	}
	return ""
}

func isNumber(v any) bool {
	switch x := v.(type) {
	case float64:
		return true
	case string:
		_, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return err == nil
	}
	return false
}

func equal(a, b any) bool {
	if x, ok := a.(bool); ok {
		return x == Truthy(b)
	}
	if y, ok := b.(bool); ok {
		return y == Truthy(a)
	}
	if isNumber(a) && isNumber(b) {
		return math.Abs(AsNumber(a)-AsNumber(b)) < 1e-9
	}
	return strings.EqualFold(strings.TrimSpace(AsText(a)), strings.TrimSpace(AsText(b)))
}

type scopeChain []map[string]any

func (s scopeChain) find(name string) (map[string]any, bool) {
	for i := len(s) - 1; i >= 0; i-- {
		if _, ok := s[i][name]; ok {
			return s[i], true
		}
	}
	return nil, false
}

type context struct {
	velocity int
	pad      string
	locals   scopeChain
}

func (m *Machine) read(e *Expr, ctx *context, now time.Time) any {
	arg := AsText(e.Value)
	switch e.Name {
	case "armed":
		return m.armed
	case "velocity":
		return float64(ctx.velocity)
	case "last_pad":
		if n := len(m.history); n > 0 {
			return m.host.PadLabel(m.history[n-1].Pad)
		}
		return ""
	case "since_hit":
		if n := len(m.history); n > 0 {
			return now.Sub(m.history[n-1].At).Seconds()
		}
		return float64(3600)
	case "pedal":
		return float64(m.pedal)
	case "hits":
		window := 2.0
		if len(e.Args) > 0 {
			window = AsNumber(m.eval(e.Args[0], ctx, now))
		}
		count := 0
		for i := len(m.history) - 1; i >= 0; i-- {
			if now.Sub(m.history[i].At) > time.Duration(window*float64(time.Second)) {
				break
			}
			if arg == "" || m.history[i].Pad == arg {
				count++
			}
		}
		return float64(count)
	}
	if v, ok := m.host.Read(e.Name, arg); ok {
		return v
	}
	return float64(0)
}

func (m *Machine) eval(e *Expr, ctx *context, now time.Time) any {
	if e == nil {
		return float64(0)
	}
	at := func(i int) any {
		if i < len(e.Args) {
			return m.eval(e.Args[i], ctx, now)
		}
		return float64(0)
	}
	num := func(i int) float64 { return AsNumber(at(i)) }
	switch e.Op {
	case "value":
		return e.Value
	case "var":
		if scope, ok := ctx.locals.find(e.Name); ok {
			return scope[e.Name]
		}
		if v, ok := m.variables[e.Name]; ok {
			return v
		}
		return float64(0)
	case "read":
		return m.read(e, ctx, now)
	case "and":
		for i := range e.Args {
			if !Truthy(at(i)) {
				return false
			}
		}
		return true
	case "or":
		for i := range e.Args {
			if Truthy(at(i)) {
				return true
			}
		}
		return false
	case "not":
		return !Truthy(at(0))
	case "eq":
		return equal(at(0), at(1))
	case "ne":
		return !equal(at(0), at(1))
	case "lt":
		return num(0) < num(1)
	case "gt":
		return num(0) > num(1)
	case "le":
		return num(0) <= num(1)
	case "ge":
		return num(0) >= num(1)
	case "add":
		return num(0) + num(1)
	case "sub":
		return num(0) - num(1)
	case "mul":
		return AsNumber(num(0) * num(1))
	case "div":
		if d := num(1); d != 0 {
			return AsNumber(num(0) / d)
		}
		return float64(0)
	case "mod":
		if d := num(1); d != 0 {
			return AsNumber(math.Mod(num(0), d))
		}
		return float64(0)
	case "min":
		return math.Min(num(0), num(1))
	case "max":
		return math.Max(num(0), num(1))
	case "round":
		return math.Round(num(0))
	case "floor":
		return math.Floor(num(0))
	case "abs":
		return math.Abs(num(0))
	case "random":
		low, high := math.Round(num(0)), math.Round(num(1))
		if high < low {
			low, high = high, low
		}
		if high-low > 1e9 {
			return low
		}
		return low + float64(rand.IntN(int(high-low)+1))
	case "join":
		var out strings.Builder
		for i := range e.Args {
			out.WriteString(AsText(at(i)))
			if out.Len() > maxTextValue {
				break
			}
		}
		text := out.String()
		if len(text) > maxTextValue {
			text = strings.ToValidUTF8(text[:maxTextValue], "")
		}
		return text
	case "contains":
		return strings.Contains(strings.ToLower(AsText(at(0))), strings.ToLower(AsText(at(1))))
	case "between":
		v := num(0)
		return v >= num(1) && v <= num(2)
	case "pick":
		if Truthy(at(0)) {
			return at(1)
		}
		return at(2)
	}
	return float64(0)
}
