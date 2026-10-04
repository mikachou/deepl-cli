package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/adrg/xdg"
	"github.com/chzyer/readline"
	"github.com/fatih/color"
)

const appName = "deepl-cli"

const freeBaseURL = "https://api-free.deepl.com/v2/"
const proBaseURL = "https://api.deepl.com/v2/"

// autoLang means the source language is detected by DeepL
const autoLang = "auto"

var formalities = []string{"default", "more", "less", "prefer_more", "prefer_less"}

type Config struct {
	APIKey          string `toml:"api_key"`
	Formality       string `toml:"formality"`
	CmdHistoryLimit int    `toml:"cmd_history_limit"`
	SourceLang      string `toml:"source_lang"`
	TargetLang      string `toml:"target_lang"`
}

var config Config

// Language represents a single language from the DeepL API
type Language struct {
	Language          string `json:"language"`
	Name              string `json:"name"`
	SupportsFormality bool   `json:"supports_formality"`
}

type TranslateRequest struct {
	Text       []string `json:"text"`
	SourceLang string   `json:"source_lang,omitempty"`
	TargetLang string   `json:"target_lang"`
	Formality  string   `json:"formality,omitempty"`
}

type TranslateResponse struct {
	Translations []struct {
		DetectedSourceLanguage string `json:"detected_source_language"`
		Text                   string `json:"text"`
	} `json:"translations"`
}

const welcomeMessage = `
To use the deepl-cli app, you must first configure your DeepL API key.

Please enter:
  .set api_key <your_api_key>

If you don’t have an API key, visit:
  https://www.deepl.com/pro-api

Note: The free plan (keys ending with ":fx") is supported.
`

func main() {
	if err := setup(); err != nil {
		fmt.Println("Error setting up config:", err)
		return
	}

	if config.APIKey == "" {
		color.New(color.FgYellow).Print(welcomeMessage)
		fmt.Println("")
	}

	color.New(color.FgYellow).Println("Type .help for more information.")

	historyFile := getDataFile("cmd_history.txt")
	rl, err := readline.NewEx(&readline.Config{
		Prompt:            ">>> ",
		HistoryFile:       historyFile,
		HistoryLimit:      config.CmdHistoryLimit,
		HistorySearchFold: true, // case-insensitive Ctrl-R search
		InterruptPrompt:   "^C",
		EOFPrompt:         ".quit",
	})
	if err != nil {
		panic(err)
	}

	if err := trimHistoryFile(historyFile, config.CmdHistoryLimit); err != nil {
		log.Printf("Error trimming history at startup: %v", err)
	}

	defer func() {
		if err := trimHistoryFile(historyFile, config.CmdHistoryLimit); err != nil {
			log.Printf("Error trimming history on close: %v", err)
		}
		rl.Close()
	}()

	for {
		rl.SetPrompt(prompt())
		input, err := rl.Readline()
		if errors.Is(err, readline.ErrInterrupt) {
			continue
		}
		if errors.Is(err, io.EOF) {
			fmt.Println()
			break
		}
		if err != nil {
			fmt.Println("Error reading input:", err)
			return
		}

		input = strings.TrimSpace(input)
		parts := strings.Fields(input)
		if len(parts) == 0 {
			continue
		}

		command := parts[0]
		args := parts[1:]

		var cmdErr error
		switch command {
		case ".quit":
			return
		case ".help":
			handleHelpCommand()
		case ".lang":
			cmdErr = handleLangCommand(args)
		case ".set":
			cmdErr = handleSetCommand(args)
		default:
			if strings.HasPrefix(command, ".") {
				cmdErr = fmt.Errorf("unknown command: %s (type .help)", command)
			} else {
				cmdErr = handleTranslation(input)
			}
		}
		if cmdErr != nil {
			color.New(color.FgRed, color.Bold).Println("Error:", cmdErr)
		}
	}
}

func prompt() string {
	if config.TargetLang == "" {
		return ">>> "
	}
	yellow := "\033[33m"
	reset := "\033[0m"
	return yellow + strings.ToLower(config.SourceLang+" "+config.TargetLang) + " >>> " + reset
}

func trimHistoryFile(filename string, maxLines int) error {
	lines, err := readHistory(filename)
	if err != nil {
		return err
	}
	if lines == nil {
		return nil // File doesn't exist, nothing to trim
	}

	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}

	return os.WriteFile(filename, []byte(strings.Join(lines, "\n")+"\n"), 0644)
}

func readHistory(filename string) ([]string, error) {
	file, err := os.Open(filename)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer file.Close()

	var lines []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines, scanner.Err()
}

func handleTranslation(text string) error {
	if config.TargetLang == "" {
		return fmt.Errorf("no language selected. Use .lang <source> <target> to select one")
	}

	resp, err := translate(text)
	if err != nil {
		return err
	}

	for _, t := range resp.Translations {
		if config.SourceLang == autoLang {
			color.New(color.FgGreen).Printf("[%s] ", strings.ToLower(t.DetectedSourceLanguage))
		}
		color.New(color.FgCyan, color.Bold).Println(t.Text)
	}
	fmt.Println()
	return nil
}

func translate(text string) (*TranslateResponse, error) {
	reqBody := TranslateRequest{
		Text:       []string{text},
		TargetLang: config.TargetLang,
	}
	if config.SourceLang != autoLang {
		reqBody.SourceLang = config.SourceLang
	}
	if config.Formality != "default" {
		reqBody.Formality = config.Formality
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("could not encode request: %w", err)
	}

	body, err := apiRequest("POST", "translate", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}

	var resp TranslateResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("could not unmarshal json: %w", err)
	}
	if len(resp.Translations) == 0 {
		return nil, fmt.Errorf("no translation found")
	}
	return &resp, nil
}

func getLanguages(kind string) ([]Language, error) {
	body, err := apiRequest("GET", "languages?type="+kind, nil)
	if err != nil {
		return nil, err
	}

	var languages []Language
	if err := json.Unmarshal(body, &languages); err != nil {
		return nil, fmt.Errorf("could not unmarshal json: %w", err)
	}
	return languages, nil
}

func apiRequest(method, endpoint string, body io.Reader) ([]byte, error) {
	if config.APIKey == "" {
		return nil, fmt.Errorf("no API key configured. Use .set api_key <your_api_key>")
	}

	req, err := http.NewRequest(method, baseURL()+endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("could not create request: %w", err)
	}
	req.Header.Set("Authorization", "DeepL-Auth-Key "+config.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach DeepL API: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("could not read response body: %w", err)
	}

	switch resp.StatusCode {
	case http.StatusOK:
		return respBody, nil
	case http.StatusForbidden:
		return nil, fmt.Errorf("authorization failed, check your API key")
	case 456:
		return nil, fmt.Errorf("quota exceeded, the character limit has been reached")
	case http.StatusTooManyRequests:
		return nil, fmt.Errorf("too many requests, please wait and try again")
	}

	var apiErr struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(respBody, &apiErr) == nil && apiErr.Message != "" {
		return nil, fmt.Errorf("bad status code: %d (%s)", resp.StatusCode, apiErr.Message)
	}
	return nil, fmt.Errorf("bad status code: %d", resp.StatusCode)
}

// baseURL picks the DeepL endpoint: free API keys end with ":fx"
func baseURL() string {
	if strings.HasSuffix(config.APIKey, ":fx") {
		return freeBaseURL
	}
	return proBaseURL
}

func handleHelpCommand() {
	color.New(color.FgYellow).Println("Available commands:")
	fmt.Println(".help - Show this help message")
	fmt.Println(".quit - Exit the program")
	fmt.Println(".lang - Show current and available languages")
	fmt.Println(".lang <source> <target> - Set languages (e.g. .lang fr de)")
	fmt.Println(".lang <target> - Set target language, source is auto-detected")
	fmt.Println(".set - Show current settings")
	fmt.Println(".set <var> <value> - Set a configuration variable")
	fmt.Println("<text> - Translate text")
}

func handleLangCommand(args []string) error {
	if len(args) > 2 {
		return fmt.Errorf("usage: .lang [<source>] <target>")
	}

	targets, err := getLanguages("target")
	if err != nil {
		return err
	}
	sources, err := getLanguages("source")
	if err != nil {
		return err
	}

	if len(args) == 0 {
		color.New(color.FgYellow).Println("Usage: .lang [<source>] <target>")
		if config.TargetLang != "" {
			color.New(color.FgGreen).Print("current")
			fmt.Printf(": %s > %s\n", strings.ToLower(config.SourceLang), strings.ToLower(config.TargetLang))
		}
		printLanguages("Source languages", append([]Language{{Language: autoLang, Name: "Auto-detect"}}, sources...))
		printLanguages("Target languages", targets)
		return nil
	}

	source := autoLang
	target := args[len(args)-1]
	if len(args) == 2 {
		source = args[0]
	}

	if !strings.EqualFold(source, autoLang) {
		source, err = matchLanguage(source, sources, "source")
		if err != nil {
			return err
		}
	} else {
		source = autoLang
	}
	target, err = matchLanguage(target, targets, "target")
	if err != nil {
		return err
	}

	config.SourceLang = source
	config.TargetLang = target
	return writeConfig()
}

func matchLanguage(code string, languages []Language, kind string) (string, error) {
	code = strings.ToUpper(code)
	var variants []string
	for _, lang := range languages {
		if strings.ToUpper(lang.Language) == code {
			return code, nil
		}
		if strings.HasPrefix(strings.ToUpper(lang.Language), code+"-") {
			variants = append(variants, strings.ToLower(lang.Language))
		}
	}
	if len(variants) > 0 {
		return "", fmt.Errorf("ambiguous %s language %s, use one of: %s", kind, strings.ToLower(code), strings.Join(variants, ", "))
	}
	return "", fmt.Errorf("unknown %s language: %s", kind, strings.ToLower(code))
}

func printLanguages(title string, languages []Language) {
	color.New(color.FgYellow).Printf("%s:\n", title)
	for _, lang := range languages {
		color.New(color.FgGreen).Printf("  %s", strings.ToLower(lang.Language))
		fmt.Printf(": %s\n", lang.Name)
	}
}

func handleSetCommand(args []string) error {
	if len(args) == 0 {
		color.New(color.FgYellow).Println("Usage: .set <variable> <value>")
		color.New(color.FgGreen).Printf("api_key")
		fmt.Printf(": %s\n", maskKey(config.APIKey))
		color.New(color.FgGreen).Printf("formality")
		fmt.Printf(": %s (%s)\n", config.Formality, strings.Join(formalities, ", "))
		color.New(color.FgGreen).Printf("cmd_history_limit")
		fmt.Printf(": %d\n", config.CmdHistoryLimit)
		return nil
	}

	if len(args) != 2 {
		return fmt.Errorf("invalid number of arguments")
	}

	varName := args[0]
	varValue := args[1]

	switch varName {
	case "api_key":
		config.APIKey = varValue
	case "formality":
		valid := false
		for _, f := range formalities {
			if f == varValue {
				valid = true
			}
		}
		if !valid {
			return fmt.Errorf("invalid value for formality: %s (expected one of %s)", varValue, strings.Join(formalities, ", "))
		}
		config.Formality = varValue
	case "cmd_history_limit":
		val, err := strconv.Atoi(varValue)
		if err != nil || val <= 0 {
			return fmt.Errorf("invalid value for cmd_history_limit: %s", varValue)
		}
		config.CmdHistoryLimit = val
	default:
		return fmt.Errorf("unknown variable: %s", varName)
	}

	return writeConfig()
}

func maskKey(key string) string {
	if len(key) <= 8 {
		return key
	}
	return key[:4] + strings.Repeat("*", len(key)-8) + key[len(key)-4:]
}

func getConfigFile() string {
	return filepath.Join(xdg.ConfigHome, appName, "config.toml")
}

func getDataFile(name string) string {
	return filepath.Join(xdg.DataHome, appName, name)
}

func writeConfig() error {
	file, err := os.Create(getConfigFile())
	if err != nil {
		return fmt.Errorf("could not create config file: %w", err)
	}
	defer file.Close()

	if err := toml.NewEncoder(file).Encode(config); err != nil {
		return fmt.Errorf("could not encode config to file: %w", err)
	}

	return nil
}

func setup() error {
	if err := os.MkdirAll(filepath.Join(xdg.DataHome, appName), 0755); err != nil {
		return fmt.Errorf("could not create app data dir: %w", err)
	}
	return setupConfig()
}

func setupConfig() error {
	const defaultFormality = "default"
	const defaultCmdHistoryLimit = 100

	if err := os.MkdirAll(filepath.Join(xdg.ConfigHome, appName), 0755); err != nil {
		return fmt.Errorf("could not create app config dir: %w", err)
	}

	md, err := toml.DecodeFile(getConfigFile(), &config)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("could not decode config file: %w", err)
	}

	needsWrite := os.IsNotExist(err)

	if !md.IsDefined("api_key") {
		needsWrite = true
	}

	if !md.IsDefined("formality") {
		config.Formality = defaultFormality
		needsWrite = true
	}

	if !md.IsDefined("cmd_history_limit") {
		config.CmdHistoryLimit = defaultCmdHistoryLimit
		needsWrite = true
	}

	if config.TargetLang != "" && config.SourceLang == "" {
		config.SourceLang = autoLang
	}

	if needsWrite {
		return writeConfig()
	}

	return nil
}
