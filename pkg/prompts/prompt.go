package prompts

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-cli-go/pkg/cmd/style"
	"github.com/cyberark/conjur-cli-go/pkg/utils"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// Option represents a selectable option in a prompt
type Option struct {
	Label string
	Value string
}

// isTerminal is a test-overridable seam for term.IsTerminal.
var isTerminal = term.IsTerminal

// PromptingAvailable reports whether it's safe to attempt an interactive
// prompt: both stdin and stdout must be real terminals. Callers that want to
// fill a missing required value via prompting (as opposed to the
// unconditional "ask if empty" helpers like MaybeAskForUsername) must check
// this first, so a piped/CI invocation fails fast instead of blocking on a
// read that will never resolve.
func PromptingAvailable() bool {
	return isTerminal(int(os.Stdin.Fd())) && isTerminal(int(os.Stdout.Fd()))
}

// AskForValue prompts for a single value by name, e.g. a missing required
// flag or positional argument. Callers must confirm PromptingAvailable()
// before calling.
func AskForValue(name string) (string, error) {
	return input(fmt.Sprintf("Enter a value for %s:", name))
}

// AskForSecretValue is AskForValue, except the input is masked (not echoed
// to the terminal), for prompting a secret value rather than an
// identifier/flag name. Unlike other prompts, it never falls back to huh's
// accessible (plain-text line) mode: that mode doesn't guarantee the input
// stays masked, so if a real interactive terminal isn't available on both
// stdin and stdout, this fails outright rather than risk echoing a secret.
func AskForSecretValue(name string) (string, error) {
	if !isTerminal(int(os.Stdin.Fd())) || !isTerminal(int(os.Stdout.Fd())) {
		return "", fmt.Errorf("value for %s cannot be requested in non-interactive mode", name)
	}
	var value string
	err := huh.NewForm(huh.NewGroup(huh.NewInput().
		EchoMode(huh.EchoModeNone).
		Title(fmt.Sprintf("Enter a value for %s (it will not be echoed):", name)).
		Value(&value).
		Validate(validateNotEmpty()),
	)).
		WithTheme(style.GetTheme()).
		Run()
	return strings.TrimSpace(value), err
}

// AskForPrompt presents a prompt to retrieve a custom message from the user
func AskForPrompt(ctx context.Context, message string, timeout time.Duration) (string, error) {
	var userInput string
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title(message).
				Value(&userInput).
				Validate(validateNotEmpty()),
		),
	).
		WithTheme(style.GetTheme()).
		WithAccessible(useAccessibleForm())

	//TODO: accessible mode ignores ctx
	ctxWithTimeout, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	err := form.RunWithContext(ctxWithTimeout)
	if errors.Is(ctx.Err(), context.Canceled) {
		// if context was canceled it means that the challenge was satisfied without user input
		// and the best method to cleanup is to make huh thinks user canceled the input
		form.Update(tea.KeyPressMsg{Mod: tea.ModCtrl, Code: 'c'})
		return "", nil
	}
	return strings.TrimSpace(userInput), err
}

// AskForPrompts presents a series of prompts to retrieve custom messages from the user
func AskForPrompts(ctx context.Context, title string, messages []string, timeout time.Duration) ([]string, error) {
	answers := make([]string, len(messages))
	fields := make([]huh.Field, len(messages)+1)
	fields[0] = huh.NewNote().Title(title)
	for i, message := range messages {
		fields[i+1] = huh.NewInput().
			Title(message).
			Value(&answers[i]).
			Validate(validateNotEmpty())
	}
	form := huh.NewForm(
		huh.NewGroup(fields...)).
		WithTheme(style.GetTheme()).
		WithAccessible(useAccessibleForm())

	//TODO: accessible mode ignores ctx
	ctxWithTimeout, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	err := form.RunWithContext(ctxWithTimeout)
	return answers, err
}

// AskForMFAMechanism presents a prompt to select MFA mechanism to use
func AskForMFAMechanism(options []Option) (string, error) {
	o := make([]huh.Option[string], len(options))
	for i, option := range options {
		o[i] = huh.NewOption(option.Label, option.Value)
	}
	return option(
		o,
		"Select MFA Mechanism",
		"Please select the multi factor authentication mechanism you want to use.",
	)
}

// MaybeAskForCredentials optionally presents a prompt to retrieve missing username and/or password from the user
func MaybeAskForCredentials(username, password string) (string, string, error) {
	var err error
	username, err = MaybeAskForUsername(username)
	if err != nil {
		return "", "", err
	}
	password, err = MaybeAskForPassword(password)
	if err != nil {
		return "", "", err
	}
	return username, password, nil
}

// MaybeAskForUsername optionally presents a prompt to retrieve missing username from the user
func MaybeAskForUsername(username string) (string, error) {
	if len(username) > 0 {
		return username, nil
	}
	return input("Enter your username to log into Idira Secrets Manager:")
}

// MaybeAskForUserID is like MaybeAskForUsername, but for the SaaS user (Identity)
// login path, which cannot authenticate hosts: an interactively entered host id
// ("host/<path>" or "host:<path>") is rejected. A value passed in
// non-interactively is returned unchanged.
func MaybeAskForUserID(username string) (string, error) {
	if len(username) > 0 {
		return username, nil
	}
	return inputWithValidation("Enter your username to log into Idira Secrets Manager:", validateNotHost())
}

// MaybeAskForPassword optionally presents a prompt to retrieve missing password from the user
func MaybeAskForPassword(password string) (string, error) {
	if len(password) > 0 {
		return password, nil
	}
	return passwordInput("Please enter your password (it will not be echoed):")
}

// MaybeAskForChangePassword optionally presents a prompt to retrieve missing new password from the user
func MaybeAskForChangePassword(newPassword string) (string, error) {
	if len(newPassword) > 0 {
		return newPassword, nil
	}
	return passwordInput("Please enter a new password (it will not be echoed):")
}

// MaybeAskForConnectionDetails presents a prompt to retrieve missing Conjur account and/or URL from the user
func MaybeAskForConnectionDetails(account, applianceURL string, cmd *cobra.Command) (string, string, error) {
	var err error
	applianceURL, err = MaybeAskForURL(applianceURL, cmd)
	if err != nil {
		return "", "", err
	}
	if len(account) > 0 {
		return account, applianceURL, nil
	}
	account, err = input("Enter your organization account name:")
	return account, applianceURL, err
}

// MaybeAskForURL presents a prompt to retrieve missing Conjur URL from the user
func MaybeAskForURL(applianceURL string, _ *cobra.Command) (string, error) {
	if len(applianceURL) > 0 {
		return applianceURL, nil
	}
	var err error
	applianceURL, err = input("Enter the URL of your Idira Secrets Manager service:")
	if err != nil {
		return "", err
	}
	_, err = url.ParseRequestURI(applianceURL)
	return applianceURL, err
}

// MaybeAskToOverwriteFile checks if a file exists and asks the user if they want to overwrite it.
func MaybeAskToOverwriteFile(filePath string) error {
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		return nil
	}
	return AskToOverwriteFile(filePath)
}

// AskToOverwriteFile presents a prompt to get confirmation from a user to overwrite a file
func AskToOverwriteFile(filePath string) error {
	ok, err := confirm(fmt.Sprintf("File %s exists. Overwrite?", filePath), "")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("not overwriting %s", filePath)
	}
	return nil
}

// AskToTrustCert presents a prompt to get confirmation from a user to trust a certificate
func AskToTrustCert(cert utils.ServerCert) error {
	var warning string
	if cert.SelfSigned {
		warning += "\nWARNING: This is a self-signed certificate. " +
			"Please verify that this is the correct certificate before trusting it.\n"
	}
	if cert.UntrustedCA {
		warning += "\nWARNING: This certificate is signed by an untrusted CA. " +
			"Please verify that this is the correct certificate before trusting it.\n"
	}

	warning += fmt.Sprintf("\nThe server's certificate Sha256 fingerprint is %s.\n", cert.Fingerprint) +
		"Please verify this certificate on Idira Secrets Manager using command:\n" +
		"openssl x509 -fingerprint -sha256 -noout -in ~conjur/etc/ssl/conjur.pem\n\n" +
		fmt.Sprintf("Certificate issuer organization: %s\n", strings.Join(cert.Issuer.Organization, ",")) +
		fmt.Sprintf("Certificate issuer common name: %s\n", cert.Issuer.CommonName) +
		fmt.Sprintf("Certificate creation date: %s\n", cert.CreationDate) +
		fmt.Sprintf("Certificate expiration date: %s\n", cert.ExpirationDate)

	ok, err := confirm("Do you want to trust this certificate?", warning)
	if !ok {
		return errors.New("Based on your selection, this certificate will not be trusted")
	}
	return err
}

// MaybeAskForEnvironment presents a prompt to retrieve missing environment from the user
func MaybeAskForEnvironment(env string) (string, error) {
	if len(env) > 0 {
		return env, nil
	}
	options := make([]huh.Option[string], 0, len(conjurapi.SupportedEnvironments))
	for _, e := range conjurapi.SupportedEnvironments {
		environmentType := conjurapi.EnvironmentType(e)
		// Temporary fix to make tests pass with the old conjur-api-go branding.
		// Remove this local override and restore the FullName()-based label once
		// the rebranding changes are merged to conjur-api-go.
		// options = append(options, huh.NewOption(environmentType.FullName(), environmentType.String()))
		options = append(options, huh.NewOption(environmentLabel(environmentType), environmentType.String()))
	}
	return option(
		options,
		"Select the environment you want to use:",
		"The environment you want to use.",
	)
}

func environmentLabel(environmentType conjurapi.EnvironmentType) string {
	switch environmentType {
	case conjurapi.EnvironmentSaaS:
		return "Idira Secrets Manager, SaaS"
	case conjurapi.EnvironmentSH:
		return "Idira Secrets Manager, Self-Hosted"
	default:
		return environmentType.FullName()
	}
}

func passwordInput(title string) (string, error) {
	if !isTerminal(int(os.Stdin.Fd())) {
		return "", fmt.Errorf("user password cannot be requested in non-interactive mode")
	}
	var password string
	err := huh.NewForm(huh.NewGroup(huh.NewInput().
		EchoMode(huh.EchoModeNone).
		Title(title).
		Value(&password).
		Validate(validateNotEmpty()),
	)).
		WithTheme(style.GetTheme()).
		WithAccessible(useAccessibleForm()).
		Run()
	return strings.TrimSpace(password), err
}

func input(title string) (string, error) {
	return inputWithValidation(title, validateNotEmpty())
}

// inputWithValidation is input with a custom validator.
func inputWithValidation(title string, validate func(string) error) (string, error) {
	var userInput string
	err := huh.NewForm(huh.NewGroup(
		huh.NewInput().
			Title(title).
			Value(&userInput).
			Validate(validate),
	)).
		WithTheme(style.GetTheme()).
		WithAccessible(useAccessibleForm()).
		Run()
	return strings.TrimSpace(userInput), err
}

// option presents a prompt to select an option from a list
func option(options []huh.Option[string], title string, description string) (string, error) {
	var selected string
	err := huh.NewForm(huh.NewGroup(
		huh.NewSelect[string]().
			Title(title).
			Options(options...).
			Value(&selected).
			Description(description),
	)).
		WithTheme(style.GetTheme()).
		WithAccessible(useAccessibleForm()).
		Run()
	return selected, err
}

// confirm presents a yes/no prompt
func confirm(message, description string) (bool, error) {
	var userInput bool
	err := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().
			Title(message).
			Value(&userInput).
			Description(description),
	)).
		WithTheme(style.GetTheme()).
		WithAccessible(useAccessibleForm()).
		Run()
	return userInput, err
}

func useAccessibleForm() bool {
	return !isTerminal(int(os.Stdout.Fd()))
}

func validateNotEmpty() func(s string) error {
	return func(s string) error {
		if len(strings.TrimSpace(s)) == 0 {
			return fmt.Errorf("input cannot be empty")
		}
		return nil
	}
}

// validateNotHost rejects empty input and host identifiers.
func validateNotHost() func(s string) error {
	notEmpty := validateNotEmpty()
	return func(s string) error {
		if err := notEmpty(s); err != nil {
			return err
		}
		if isHostID(s) {
			return fmt.Errorf("host identities cannot be entered here; enter a user identity")
		}
		return nil
	}
}

func isHostID(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasPrefix(s, "host/") || strings.HasPrefix(s, "host:")
}

// Confirm asks a yes/no question, defaulting to "no". Callers must confirm
// PromptingAvailable() before calling.
func Confirm(title string) (bool, error) {
	var ok bool
	err := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().
			Title(title).
			Affirmative("Yes").
			Negative("No").
			Value(&ok),
	)).
		WithTheme(style.GetTheme()).
		WithAccessible(useAccessibleForm()).
		Run()
	return ok, err
}
