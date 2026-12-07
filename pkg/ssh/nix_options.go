package ssh

import (
	"strings"

	"github.com/pkg/errors"

	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/mihakrumpestar/panix/pkg/shellquote"
)

const (
	nixSSHLegacySeparators = " \t\n\r"
	nixSSHShellSeparators   = " \t"
	sshConfigWhitespace    = " \t\r\n"

	// OpenSSH's getopt option string in ssh.c, split by operand arity.
	sshFlagsWithoutOperand = "1246ACGKMNTVXYZafgknqstvxy"
	sshFlagsWithOperand    = "BDEFIJLOPQRSWbceilmopw"
)

var (
	errUnterminatedNixSSHQuote  = errors.New("unterminated quote in SSH options")
	errUnrepresentableNixSSHArg = errors.New("this Nix version cannot represent an empty SSH argument or one containing whitespace")
	errInvalidSSHArgs           = errors.New("expected only SSH flags with their required operands")
	errEmptySSHConfigPath       = errors.New("the active -F option needs a non-empty filename")
)

type sshArgScan struct {
	configFile        string
	overridesEndpoint bool
}

func splitNixSSHArgs(value string, info nixver.Info) ([]string, error) {
	if !info.UsesShellSplitSSHOptions() {
		// tokenizeString uses only these four bytes, not Unicode whitespace.
		return strings.FieldsFunc(value, func(r rune) bool {
			return strings.ContainsRune(nixSSHLegacySeparators, r)
		}), nil
	}

	return splitNixSSHShellWords(value)
}

func joinNixSSHArgs(args []string, info nixver.Info) (string, error) {
	if !info.UsesShellSplitSSHOptions() {
		for _, arg := range args {
			if arg == "" || strings.ContainsAny(arg, nixSSHLegacySeparators) {
				return "", errUnrepresentableNixSSHArg
			}
		}

		return strings.Join(args, " "), nil
	}

	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = shellquote.QuoteIfNeeded(arg)
	}

	return strings.Join(quoted, " "), nil
}

// splitNixSSHShellWords mirrors Nix's shellSplitString. It does not evaluate
// shell syntax or expand anything.
func splitNixSSHShellWords(value string) ([]string, error) {
	var args []string

	for {
		value = strings.TrimLeft(value, nixSSHShellSeparators)
		// A bare trailing backslash does not start a word in Nix.
		if value == "" || value == `\` {
			return args, nil
		}

		word, rest, err := readNixSSHShellWord(value)
		if err != nil {
			return nil, err
		}

		args = append(args, word)
		value = rest
	}
}

func readNixSSHShellWord(value string) (string, string, error) {
	var (
		word  strings.Builder
		quote byte
	)

	for value != "" {
		current := value[0]
		value = value[1:]

		switch {
		case quote != 0 && current == quote:
			quote = 0
		case quote == 0 && strings.ContainsRune(`'"`, rune(current)):
			quote = current
		case quote == 0 && strings.ContainsRune(nixSSHShellSeparators, rune(current)):
			return word.String(), value, nil
		default:
			value = appendNixSSHShellByte(&word, current, quote, value)
		}
	}

	if quote != 0 {
		return "", "", errUnterminatedNixSSHQuote
	}

	return word.String(), "", nil
}

func appendNixSSHShellByte(word *strings.Builder, current, quote byte, value string) string {
	if current == '\\' && quote != '\'' {
		if value == "" {
			return ""
		}

		// In double quotes, only these four bytes lose the backslash.
		if quote == 0 || strings.ContainsRune("$`\"\\", rune(value[0])) {
			current, value = value[0], value[1:]
		}
	}

	word.WriteByte(current)

	return value
}

// scanSSHArgs looks for the config file and endpoint overrides without
// interpreting values of other options or invoking SSH.
func scanSSHArgs(args []string) (sshArgScan, error) {
	var (
		scan          sshArgScan
		hasConfigFile bool
	)

	for len(args) > 0 {
		flag, operand, rest, err := consumeSSHOption(args)
		if err != nil {
			return sshArgScan{}, err
		}

		args = rest

		switch flag {
		case 'F':
			hasConfigFile = true
			scan.configFile = operand
		case 'l', 'p':
			scan.overridesEndpoint = true
		case 'o':
			scan.overridesEndpoint = scan.overridesEndpoint || sshOptionOverridesEndpoint(operand)
		}
	}

	if hasConfigFile && scan.configFile == "" {
		return sshArgScan{}, errEmptySSHConfigPath
	}

	if strings.EqualFold(scan.configFile, "none") {
		scan.configFile = "none"
	}

	return scan, nil
}

// consumeSSHOption consumes one short option cluster and any separate operand.
// The flag byte is zero if no option in the cluster took an operand.
func consumeSSHOption(args []string) (byte, string, []string, error) {
	cluster, rest := args[0], args[1:]
	// The caller appends more flags and the destination. Positional
	// arguments and an end-of-options marker are not allowed here.
	if len(cluster) < 2 || cluster[0] != '-' || cluster[1] == '-' {
		return 0, "", nil, errInvalidSSHArgs
	}

	options := strings.TrimLeft(cluster[1:], sshFlagsWithoutOperand)
	if options == "" {
		return 0, "", rest, nil
	}

	flag, attached := options[0], options[1:]
	if !strings.ContainsRune(sshFlagsWithOperand, rune(flag)) {
		return 0, "", nil, errInvalidSSHArgs
	}

	// An option with an operand ends the cluster.
	if attached != "" {
		return flag, attached, rest, nil
	}

	if len(rest) > 0 {
		return flag, rest[0], rest[1:], nil
	}

	return 0, "", nil, errInvalidSSHArgs
}

func sshOptionOverridesEndpoint(operand string) bool {
	keyword, rest := splitSSHOptionKeyword(operand)
	if keyword == "" {
		keyword, _ = splitSSHOptionKeyword(rest)
	}

	switch strings.ToLower(keyword) {
	case "hostname", "user", "port":
		return true
	default:
		return false
	}
}

// splitSSHOptionKeyword mirrors the keyword portion of OpenSSH's strdelim,
// including its optional equals separator and double quotes. The remaining
// directive is intentionally not validated here.
func splitSSHOptionKeyword(line string) (string, string) {
	end := strings.IndexAny(line, sshConfigWhitespace+`"=`)
	if end < 0 {
		return line, ""
	}

	if line[end] == '"' {
		quoted, rest, ok := strings.Cut(line[end+1:], `"`)
		if !ok {
			return "", ""
		}

		return line[:end] + quoted, strings.TrimLeft(rest, sshConfigWhitespace)
	}

	rest := strings.TrimLeft(line[end+1:], sshConfigWhitespace)
	if line[end] != '=' && strings.HasPrefix(rest, "=") {
		rest = strings.TrimLeft(rest[1:], sshConfigWhitespace)
	}

	return line[:end], rest
}
