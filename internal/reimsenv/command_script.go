package reimsenv

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
)

func splitQEMUOptions(value string) []string {
	var options []string
	start := 0
	for i := 0; i < len(value); i++ {
		if value[i] != ',' {
			continue
		}
		if i+1 < len(value) && value[i+1] == ',' {
			i++ // A doubled comma belongs to the option value.
			continue
		}
		options = append(options, value[start:i])
		start = i + 1
	}
	return append(options, value[start:])
}

// ParseCommandScript reads the environment changes and literal argv emitted by reims-ctl command.
func ParseCommandScript(script string) (argv []string, setEnv map[string]string, unsetEnv []string, err error) {
	setEnv = make(map[string]string)
	for rest := strings.ReplaceAll(script, "\r\n", "\n"); rest != ""; {
		words, next, err := splitCommandScriptLine(rest)
		if err != nil {
			return nil, nil, nil, err
		}
		rest = next
		if len(words) == 0 {
			continue
		}
		switch words[0] {
		case "set":
			if len(words) >= 2 && words[1] == "--" {
				argv = words[2:]
			}
		case "export":
			if len(words) != 2 {
				return nil, nil, nil, fmt.Errorf("invalid export in command script")
			}
			key, value, ok := strings.Cut(words[1], "=")
			if !ok || !validEnvName(key) {
				return nil, nil, nil, fmt.Errorf("invalid export in command script")
			}
			for name := range setEnv {
				if sameEnvName(name, key) {
					delete(setEnv, name)
				}
			}
			unsetEnv = slices.DeleteFunc(unsetEnv, func(name string) bool { return sameEnvName(name, key) })
			setEnv[key] = value
		case "unset":
			if len(words) == 1 {
				return nil, nil, nil, fmt.Errorf("missing variable name after unset in command script")
			}
			for _, key := range words[1:] {
				if !validEnvName(key) {
					return nil, nil, nil, fmt.Errorf("invalid unset in command script")
				}
				for name := range setEnv {
					if sameEnvName(name, key) {
						delete(setEnv, name)
					}
				}
				if !slices.ContainsFunc(unsetEnv, func(name string) bool { return sameEnvName(name, key) }) {
					unsetEnv = append(unsetEnv, key)
				}
			}
		case "exec":
			if len(words) < 2 || words[1] == "" {
				return nil, nil, nil, fmt.Errorf("missing executable after exec in command script")
			}
			// Recent reims-ctl scripts keep QEMU's argv in set -- and redirect
			// exec "$@" to the VM log. The plugin owns its own log handles.
			if words[1] == "$@" {
				logRedirect := len(words) == 5 && words[2] == ">>" && words[3] != "" && words[4] == "2>&1"
				if len(argv) == 0 || argv[0] == "" || len(words) != 2 && !logRedirect {
					return nil, nil, nil, fmt.Errorf("invalid positional exec in command script")
				}
				return argv, setEnv, unsetEnv, nil
			}
			return words[1:], setEnv, unsetEnv, nil
		}
	}
	return nil, nil, nil, fmt.Errorf("missing exec in command script")
}

// ApplyEnvChanges returns a child environment with the given variables set or removed.
func ApplyEnvChanges(base []string, setEnv map[string]string, unsetEnv []string) []string {
	env := make([]string, 0, len(base)+len(setEnv))
nextEntry:
	for _, entry := range base {
		// Windows drive working-directory entries begin with '=' and have no override.
		key, _, _ := strings.Cut(entry, "=")
		if slices.ContainsFunc(unsetEnv, func(name string) bool { return sameEnvName(name, key) }) {
			continue
		}
		for name := range setEnv {
			if sameEnvName(name, key) {
				continue nextEntry
			}
		}
		env = append(env, entry)
	}
	for key, value := range setEnv {
		env = append(env, key+"="+value)
	}
	return env
}

func sameEnvName(a, b string) bool {
	return a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

func validEnvName(name string) bool {
	return name != "" && strings.IndexFunc(name[:1], func(c rune) bool { return c >= '0' && c <= '9' }) == -1 &&
		strings.IndexFunc(name, func(c rune) bool {
			return c != '_' && !(c >= 'A' && c <= 'Z') && !(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9')
		}) == -1
}

// splitCommandScriptLine reads the literal shell words emitted by reims-ctl,
// including adjacent quoted fragments and backslash-newline continuations.
func splitCommandScriptLine(line string) ([]string, string, error) {
	var words []string
	var word strings.Builder
	var quote byte
	started := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == '\\' && quote != '\'' {
			if i+1 == len(line) {
				return nil, "", fmt.Errorf("unfinished escape in command script")
			}
			next := line[i+1]
			switch {
			case next == '\n':
				i++
				continue
			case quote == 0 || strings.ContainsRune("\"\\$\x60", rune(next)):
				word.WriteByte(next)
				started = true
				i++
				continue
			}
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			} else {
				word.WriteByte(c)
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			started = true
		case ' ', '\t', '\n':
			if started {
				words = append(words, word.String())
				word.Reset()
				started = false
			}
			if c == '\n' {
				return words, line[i+1:], nil
			}
		case '#':
			if !started {
				_, rest, _ := strings.Cut(line[i:], "\n")
				return words, rest, nil
			}
			word.WriteByte(c)
		default:
			word.WriteByte(c)
			started = true
		}
	}
	if quote != 0 {
		return nil, "", fmt.Errorf("unterminated quote in command script")
	}
	if started {
		words = append(words, word.String())
	}
	return words, "", nil
}
