package hookvm

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const regexpCompileCost = 32 << 10

func (e *vm) checkRepeat(elemLen, cnt int64) int {
	if cnt < 0 {
		e.failf("Repeat: negative count")
	}
	rem := e.memLimit - e.memUsed
	if cnt > 0 && (rem < 0 || elemLen > rem/cnt) {
		e.fail(ErrMemoryLimit)
	}
	e.alloc(elemLen * cnt)
	return int(cnt)
}

func (e *vm) checkReplaceAlloc(baseLen, oldLen, newLen, count int) {
	rem := e.memLimit - e.memUsed
	base := int64(baseLen)
	delta := int64(newLen) - int64(oldLen)
	cnt := int64(count)
	var finalLen int64
	if delta > 0 && cnt > 0 {
		if base > rem || delta > (rem-base)/cnt {
			e.fail(ErrMemoryLimit)
		}
		finalLen = base + cnt*delta
	} else {
		finalLen = base + cnt*delta
		if finalLen < 0 {
			finalLen = 0
		}
	}
	e.alloc(finalLen)
}

func escapedQueryLen(s string) int64 {
	var n int64
	for i := 0; i < len(s); i++ {
		c := s[i]
		if ('A' <= c && c <= 'Z') || ('a' <= c && c <= 'z') || ('0' <= c && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' || c == ' ' {
			n++
		} else {
			n += 3
		}
	}
	return n
}

func (e *vm) checkEncodeQueryAlloc(m map[string][]string) {
	rem := e.memLimit - e.memUsed
	if rem < 0 {
		e.fail(ErrMemoryLimit)
	}
	var total int64
	keyOverhead := int64(len(m)) * 16
	if keyOverhead > rem {
		e.fail(ErrMemoryLimit)
	}
	total += keyOverhead
	for k, vs := range m {
		kLen := escapedQueryLen(k)
		for _, v := range vs {
			entry := kLen + 1 + escapedQueryLen(v) + 1
			if entry > rem-total {
				e.fail(ErrMemoryLimit)
			}
			total += entry
		}
	}
	e.alloc(total)
}

func jsonStringCost(s string) int64 {
	n := int64(2) // quotes
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == '<' || c == '>' || c == '&' {
			n += 6
		} else if c == '"' || c == '\\' {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// checkJSONSize bounds serialized output size iteratively before encoding so
// cyclic or DAG-amplified structures fail with ErrMemoryLimit immediately
// instead of exhausting memory inside encoding/json's internal buffer.
func (e *vm) checkJSONSize(root any) {
	rem := e.memLimit - e.memUsed
	if rem < 0 {
		e.fail(ErrMemoryLimit)
	}
	var est int64
	add := func(n int64) {
		if n > rem-est {
			e.fail(ErrMemoryLimit)
		}
		est += n
	}
	stack := []any{root}
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch x := v.(type) {
		case nil:
			add(4)
		case bool:
			add(4)
		case int64, int, float64, uint8:
			add(2)
		case string:
			add(jsonStringCost(x))
		case []byte:
			add(2 + int64(base64.StdEncoding.EncodedLen(len(x))))
		case []string:
			add(2)
			for i, s := range x {
				if i > 0 {
					add(1)
				}
				add(jsonStringCost(s))
			}
		case []any:
			add(2)
			if len(x) > 1 {
				add(int64(len(x) - 1))
			}
			for i := len(x) - 1; i >= 0; i-- {
				stack = append(stack, x[i])
			}
		case map[string]any:
			add(2)
			first := true
			for k, val := range x {
				if !first {
					add(1)
				}
				first = false
				add(jsonStringCost(k) + 1)
				stack = append(stack, val)
			}
		case map[string][]string:
			add(2)
			first := true
			for k, vs := range x {
				if !first {
					add(1)
				}
				first = false
				add(jsonStringCost(k) + 3) // key + ":" + "[]"
				for i, s := range vs {
					if i > 0 {
						add(1)
					}
					add(jsonStringCost(s))
				}
			}
		case *Request:
			if x == nil {
				add(4)
			} else {
				add(32 + jsonStringCost(x.Scheme) + jsonStringCost(x.Host) + jsonStringCost(x.Port) +
					jsonStringCost(x.Method) + jsonStringCost(x.Path) + jsonStringCost(x.RawQuery))
				stack = append(stack, x.Headers, x.Body)
			}
		case *Response:
			if x == nil {
				add(4)
			} else {
				add(24)
				stack = append(stack, x.Headers, x.Body)
			}
		default:
			add(16)
		}
	}
}

type boundedJSONWriter struct {
	vm  *vm
	buf bytes.Buffer
}

func (w *boundedJSONWriter) Write(p []byte) (int, error) {
	w.vm.alloc(int64(len(p)))
	return w.buf.Write(p)
}

func (e *vm) boundedJSONMarshal(v any) ([]byte, error) {
	e.checkJSONSize(v)
	var bw boundedJSONWriter
	bw.vm = e
	enc := json.NewEncoder(&bw)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	raw := bytes.TrimSuffix(bw.buf.Bytes(), []byte{'\n'})
	return raw, nil
}

// extractRegexpTemplate mirrors Go's regexp.extract so boundedRegexpReplaceAllString
// expands $1/${name}/$$ identically to (*regexp.Regexp).ReplaceAllString.
func extractRegexpTemplate(str string) (name string, num int, rest string, ok bool) {
	if str == "" {
		return
	}
	brace := false
	if str[0] == '{' {
		brace = true
		str = str[1:]
	}
	i := 0
	for i < len(str) {
		r, size := utf8.DecodeRuneInString(str[i:])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			break
		}
		i += size
	}
	if i == 0 {
		return
	}
	name = str[:i]
	if brace {
		if i >= len(str) || str[i] != '}' {
			return
		}
		i++
	}
	num = 0
	for j := 0; j < len(name); j++ {
		if name[j] < '0' || '9' < name[j] || num >= 1e8 {
			num = -1
			break
		}
		num = num*10 + int(name[j]) - '0'
	}
	if name[0] == '0' && len(name) > 1 {
		num = -1
	}
	rest = str[i:]
	ok = true
	return
}

func (e *vm) boundedRegexpReplaceAllString(re *regexp.Regexp, s, repl string) string {
	rem := e.memLimit - e.memUsed
	if rem < 0 {
		e.fail(ErrMemoryLimit)
	}
	entryBytes := int64((re.NumSubexp()+1)*2) * 8
	if entryBytes < 16 {
		entryBytes = 16
	}
	maxMatches := int(rem / entryBytes)
	matches := re.FindAllStringSubmatchIndex(s, maxMatches+1)
	if len(matches) > maxMatches {
		e.fail(ErrMemoryLimit)
	}
	if len(matches) == 0 {
		e.alloc(int64(len(s)))
		return s
	}
	subexpNames := re.SubexpNames()
	var out []byte
	last := 0
	appendChunk := func(chunk string) {
		if len(chunk) == 0 {
			return
		}
		e.alloc(int64(len(chunk)))
		out = append(out, chunk...)
	}
	for _, loc := range matches {
		appendChunk(s[last:loc[0]])
		tmpl := repl
		for len(tmpl) > 0 {
			before, after, ok := strings.Cut(tmpl, "$")
			if !ok {
				appendChunk(tmpl)
				break
			}
			appendChunk(before)
			tmpl = after
			if tmpl != "" && tmpl[0] == '$' {
				appendChunk("$")
				tmpl = tmpl[1:]
				continue
			}
			name, num, rest, ok := extractRegexpTemplate(tmpl)
			if !ok {
				appendChunk("$")
				continue
			}
			tmpl = rest
			if num >= 0 {
				if 2*num+1 < len(loc) && loc[2*num] >= 0 {
					appendChunk(s[loc[2*num]:loc[2*num+1]])
				}
			} else {
				for i, namei := range subexpNames {
					if name == namei && 2*i+1 < len(loc) && loc[2*i] >= 0 {
						appendChunk(s[loc[2*i]:loc[2*i+1]])
						break
					}
				}
			}
		}
		last = loc[1]
	}
	appendChunk(s[last:])
	return string(out)
}

func (e *vm) callPkg(pkg, fn string, args []any) any {
	need := func(n int) {
		if len(args) != n {
			e.failf("%s.%s expects %d arg(s)", pkg, fn, n)
		}
	}
	switch pkg {
	case "strings":
		switch fn {
		case "Contains", "HasPrefix", "HasSuffix", "Index", "TrimPrefix", "TrimSuffix", "Split", "Join", "Repeat":
			need(2)
			switch fn {
			case "Contains":
				return strings.Contains(e.str(args[0]), e.str(args[1]))
			case "HasPrefix":
				return strings.HasPrefix(e.str(args[0]), e.str(args[1]))
			case "HasSuffix":
				return strings.HasSuffix(e.str(args[0]), e.str(args[1]))
			case "Index":
				return int64(strings.Index(e.str(args[0]), e.str(args[1])))
			case "TrimPrefix":
				return strings.TrimPrefix(e.str(args[0]), e.str(args[1]))
			case "TrimSuffix":
				return strings.TrimSuffix(e.str(args[0]), e.str(args[1]))
			case "Split":
				a, sep := e.str(args[0]), e.str(args[1])
				nParts := int64(strings.Count(a, sep))
				if sep == "" {
					nParts--
				} else {
					nParts++
				}
				if nParts < 0 {
					nParts = 0
				}
				rem := e.memLimit - e.memUsed
				base := int64(len(a))
				const perPartCost = 32
				if base > rem || (nParts > 0 && perPartCost > (rem-base)/nParts) {
					e.fail(ErrMemoryLimit)
				}
				e.alloc(base + nParts*perPartCost)
				parts := strings.Split(a, sep)
				out := make([]any, len(parts))
				for i, p := range parts {
					out[i] = p
				}
				return out
			case "Join":
				ss, sep := e.strSlice(args[0]), e.str(args[1])
				var est int64
				for _, p := range ss {
					est += int64(len(p) + len(sep))
				}
				e.alloc(est)
				return strings.Join(ss, sep)
			case "Repeat":
				s := e.str(args[0])
				return strings.Repeat(s, e.checkRepeat(int64(len(s)), e.int(args[1])))
			}
		case "ToLower", "ToUpper", "TrimSpace":
			need(1)
			s := e.str(args[0])
			if fn == "TrimSpace" {
				return strings.TrimSpace(s)
			}
			e.alloc(int64(len(s)))
			if fn == "ToLower" {
				return strings.ToLower(s)
			}
			return strings.ToUpper(s)
		case "ReplaceAll":
			need(3)
			s, oldStr, newStr := e.str(args[0]), e.str(args[1]), e.str(args[2])
			e.checkReplaceAlloc(len(s), len(oldStr), len(newStr), strings.Count(s, oldStr))
			return strings.ReplaceAll(s, oldStr, newStr)
		}
	case "bytes":
		switch fn {
		case "Contains", "HasPrefix", "HasSuffix", "Equal", "Index", "Repeat":
			need(2)
			switch fn {
			case "Contains":
				return bytes.Contains(e.bytes(args[0]), e.bytes(args[1]))
			case "HasPrefix":
				return bytes.HasPrefix(e.bytes(args[0]), e.bytes(args[1]))
			case "HasSuffix":
				return bytes.HasSuffix(e.bytes(args[0]), e.bytes(args[1]))
			case "Equal":
				return bytes.Equal(e.bytes(args[0]), e.bytes(args[1]))
			case "Index":
				return int64(bytes.Index(e.bytes(args[0]), e.bytes(args[1])))
			case "Repeat":
				b := e.bytes(args[0])
				return bytes.Repeat(b, e.checkRepeat(int64(len(b)), e.int(args[1])))
			}
		case "TrimSpace", "ToLower", "ToUpper":
			need(1)
			b := e.bytes(args[0])
			e.alloc(int64(len(b)))
			if fn == "TrimSpace" {
				return append([]byte(nil), bytes.TrimSpace(b)...)
			}
			if fn == "ToLower" {
				return bytes.ToLower(b)
			}
			return bytes.ToUpper(b)
		case "ReplaceAll":
			need(3)
			b, oldB, newB := e.bytes(args[0]), e.bytes(args[1]), e.bytes(args[2])
			e.checkReplaceAlloc(len(b), len(oldB), len(newB), bytes.Count(b, oldB))
			return bytes.ReplaceAll(b, oldB, newB)
		}
	case "encoding/json":
		need(1)
		if fn == "Marshal" {
			raw, err := e.boundedJSONMarshal(args[0])
			return multiVal{raw, err}
		}
		if fn == "Decode" {
			b := e.bytes(args[0])
			e.alloc(int64(len(b)) * 4)
			var dst any
			return multiVal{dst, json.Unmarshal(b, &dst)}
		}
	case "encoding/base64":
		need(1)
		enc := base64.StdEncoding
		if strings.HasPrefix(fn, "URL") {
			enc = base64.RawURLEncoding
		}
		if strings.HasSuffix(fn, "EncodeToString") {
			b := e.bytes(args[0])
			e.alloc(int64(enc.EncodedLen(len(b))))
			return enc.EncodeToString(b)
		}
		if strings.HasSuffix(fn, "DecodeString") {
			s := e.str(args[0])
			e.alloc(int64(len(s)))
			b, err := enc.DecodeString(s)
			return multiVal{b, err}
		}
	case "encoding/hex":
		need(1)
		if fn == "EncodeToString" {
			b := e.bytes(args[0])
			e.alloc(int64(len(b) * 2))
			return hex.EncodeToString(b)
		}
		if fn == "DecodeString" {
			s := e.str(args[0])
			e.alloc(int64(len(s)))
			b, err := hex.DecodeString(s)
			return multiVal{b, err}
		}
	case "net/url":
		need(1)
		switch fn {
		case "QueryEscape":
			s := e.str(args[0])
			e.alloc(escapedQueryLen(s))
			return url.QueryEscape(s)
		case "QueryUnescape":
			out, err := url.QueryUnescape(e.str(args[0]))
			if err == nil {
				e.alloc(int64(len(out)))
			}
			return multiVal{out, err}
		case "ParseQuery":
			s := e.str(args[0])
			e.alloc(int64(len(s)) * 2)
			v, err := url.ParseQuery(s)
			return multiVal{map[string][]string(v), err}
		case "EncodeQuery":
			m, ok := args[0].(map[string][]string)
			if !ok {
				e.failf("url.EncodeQuery expects map[string][]string")
			}
			e.checkEncodeQueryAlloc(m)
			return url.Values(m).Encode()
		}
	case "regexp":
		if len(args) < 2 {
			e.failf("regexp.%s expects at least 2 args", fn)
		}
		pat, s := e.str(args[0]), e.str(args[1])
		if len(pat) > DefaultMaxRegexBytes {
			e.failf("regexp pattern exceeds %d bytes", DefaultMaxRegexBytes)
		}
		e.alloc(regexpCompileCost + int64(len(pat))*32)
		re, err := regexp.Compile(pat)
		if err != nil {
			e.fail(err)
		}
		switch fn {
		case "MatchString":
			need(2)
			return multiVal{re.MatchString(s), nil}
		case "FindString":
			need(2)
			return re.FindString(s)
		case "ReplaceAllString":
			need(3)
			return e.boundedRegexpReplaceAllString(re, s, e.str(args[2]))
		}
	case "crypto/sha256":
		need(1)
		sum := sha256.Sum256(e.bytes(args[0]))
		if fn == "Sum256" {
			return append([]byte(nil), sum[:]...)
		}
		if fn == "Sum256Hex" {
			return hex.EncodeToString(sum[:])
		}
	case "crypto/hmac":
		need(2)
		m := hmac.New(sha256.New, e.bytes(args[0]))
		m.Write(e.bytes(args[1]))
		sum := m.Sum(nil)
		if fn == "SHA256" {
			return sum
		}
		if fn == "SHA256Hex" {
			return hex.EncodeToString(sum)
		}
	case "strconv":
		need(1)
		switch fn {
		case "Atoi":
			n, err := strconv.Atoi(e.str(args[0]))
			return multiVal{int64(n), err}
		case "Itoa":
			return strconv.FormatInt(e.int(args[0]), 10)
		case "ParseBool":
			b, err := strconv.ParseBool(e.str(args[0]))
			return multiVal{b, err}
		case "FormatBool":
			return strconv.FormatBool(e.bool(args[0]))
		}
	case "errors":
		if fn == "New" {
			need(1)
			return errors.New(e.str(args[0]))
		}
	}
	e.failf("unsupported stdlib call %s.%s", pkg, fn)
	return nil
}
