package cmd

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/MayR-Labs/deployer-go/internal/tokenstore"
	"github.com/MayR-Labs/deployer-go/internal/utils"
)

// Prompts are plain numbered lists on stderr (no TUI framework).

// requireInteractive fails with a hint when deployer may not prompt
func requireInteractive(what string) error {
	if nonInteractive {
		return fmt.Errorf("%s needs input, but prompts are off (--non-interactive or CI)", what)
	}
	if !utils.StdinIsTerminal() {
		return fmt.Errorf("%s needs input, but there is no terminal to ask in", what)
	}
	return nil
}

// ask reads a line, returning def when the answer is empty
func ask(label, def string) (string, error) {
	prompt := label + ": "
	if def != "" {
		prompt = fmt.Sprintf("%s [%s]: ", label, def)
	}
	answer, err := utils.ReadLine(prompt)
	if err != nil {
		return "", err
	}
	if answer == "" {
		return def, nil
	}
	return answer, nil
}

// askRequired keeps asking until the answer is non-empty and valid
func askRequired(label, def string, valid func(string) error) (string, error) {
	for {
		answer, err := ask(label, def)
		if err != nil {
			return "", err
		}
		answer = strings.TrimSpace(answer)
		if answer == "" {
			warn("an answer is required")
			continue
		}
		if valid != nil {
			if err := valid(answer); err != nil {
				warn("%v", err)
				continue
			}
		}
		return answer, nil
	}
}

// choose shows a numbered list and returns the chosen index (def is 0-based)
func choose(title string, options []string, def int) (int, error) {
	if len(options) == 0 {
		return 0, errors.New("nothing to choose from")
	}
	plain("")
	plain("%s", utils.Colorize(utils.ColorBlue, title))
	for i, o := range options {
		marker := "  "
		if i == def {
			marker = "› "
		}
		plain("  %s%d) %s", marker, i+1, o)
	}
	for {
		answer, err := ask("Choose", strconv.Itoa(def+1))
		if err != nil {
			return 0, err
		}
		n, err := strconv.Atoi(answer)
		if err == nil && n >= 1 && n <= len(options) {
			return n - 1, nil
		}
		warn("enter a number from 1 to %d", len(options))
	}
}

// confirmDefault asks a yes/no question with a default answer. In
// non-interactive mode the answer is def.
func confirmDefault(question string, def bool) (bool, error) {
	if nonInteractive {
		return def, nil
	}
	hint := "(y/N)"
	if def {
		hint = "(Y/n)"
	}
	answer, err := utils.ReadLine(utils.Colorize(utils.ColorYellow, question+" "+hint+": "))
	if err != nil {
		return false, err
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "":
		return def, nil
	case "y", "yes":
		return true, nil
	default:
		return false, nil
	}
}

// askSecret reads a hidden, non-empty value
func askSecret(label string) (string, error) {
	for i := 0; i < 3; i++ {
		v, err := utils.ReadPassword(label + ": ")
		if err != nil {
			return "", err
		}
		if v = strings.TrimSpace(v); v != "" {
			return v, nil
		}
		warn("nothing entered")
	}
	return "", errors.New("no value entered")
}

// askNewPassword asks for a new store password (twice) and a hint
func askNewPassword() (password, hint string, err error) {
	for {
		pw, err := utils.ReadPassword(fmt.Sprintf("🔑 New password (at least %d characters): ", tokenstore.MinPasswordLength))
		if err != nil {
			return "", "", err
		}
		if len(pw) < tokenstore.MinPasswordLength {
			warn("password must be at least %d characters", tokenstore.MinPasswordLength)
			continue
		}
		again, err := utils.ReadPassword("🔑 Repeat password: ")
		if err != nil {
			return "", "", err
		}
		if pw != again {
			warn("passwords don't match, try again")
			continue
		}
		password = pw
		break
	}
	for {
		hint, err = ask("💡 Password hint (optional, stored in plain text)", "")
		if err != nil {
			return "", "", err
		}
		if hint != "" && strings.Contains(strings.ToLower(hint), strings.ToLower(password)) {
			warn("the hint can't contain the password")
			continue
		}
		return password, hint, nil
	}
}
