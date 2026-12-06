package setup

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

func IsTTY() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// Run shows the provider menu, optional API key prompt, saves config, and returns an updated Config.
func Run(cfg config.Config, in io.Reader, out io.Writer) (config.Config, error) {
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = os.Stdout
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	read := func() string {
		if !sc.Scan() {
			return ""
		}
		return strings.TrimSpace(sc.Text())
	}

	list := Providers()
	fmt.Fprint(out, "\n")
	fmt.Fprintln(out, "========================================")
	fmt.Fprintln(out, "  S Build — какую ИИ запустить?")
	fmt.Fprintln(out, "========================================")
	fmt.Fprintln(out, "  С компьютера:")
	for i, p := range list {
		if i == 2 {
			fmt.Fprintln(out, "  С сайта / по API:")
		}
		fmt.Fprintf(out, "   %d) %s\n      %s\n", i+1, p.Title, p.Hint)
	}
	last := cfg.Model
	if last == "" {
		last = cfg.Models.Default
	}
	fmt.Fprintf(out, "\n   0) Как в прошлый раз (%s)\n", last)
	fmt.Fprint(out, "\nНомер [0]: ")
	choice := read()
	if choice == "" || choice == "0" {
		if !NeedsCredentials(cfg) {
			return cfg, nil
		}
		def, err := cfg.SelectedModel()
		if err != nil {
			choice = "3"
		} else {
			p, ok := ByID(cfg.Model)
			if !ok {
				p, ok = ByID(cfg.Models.Default)
			}
			if ok && !p.Local {
				return askKeyAndApply(cfg, p, def.Model, def.BaseURL, sc, out)
			}
			choice = "3"
		}
	}
	n, err := strconv.Atoi(choice)
	if err != nil || n < 1 || n > len(list) {
		return cfg, fmt.Errorf("неизвестный выбор %q", choice)
	}
	p := list[n-1]
	modelID := p.ModelID
	baseURL := p.BaseURL

	if p.ID == "ollama" {
		fmt.Fprintln(out, "\nПроверяю Ollama на http://127.0.0.1:11434 ...")
		names := ProbeOllama(p.BaseURL)
		if len(names) == 0 {
			fmt.Fprintln(out, "Ollama не ответила. Запусти приложение Ollama и введи имя модели.")
			fmt.Fprintf(out, "Модель [%s]: ", p.ModelID)
			if s := read(); s != "" {
				modelID = s
			}
		} else {
			fmt.Fprintln(out, "Найдены модели:")
			for i, name := range names {
				if i >= 12 {
					break
				}
				fmt.Fprintf(out, "  %d) %s\n", i+1, name)
			}
			fmt.Fprint(out, "Номер или имя модели: ")
			s := read()
			if k, err := strconv.Atoi(s); err == nil && k >= 1 && k <= len(names) {
				modelID = names[k-1]
			} else if s != "" {
				modelID = s
			} else {
				modelID = names[0]
			}
		}
	}

	if p.ID == "lmstudio" {
		fmt.Fprintln(out, "\nПроверяю LM Studio на http://127.0.0.1:1234 ...")
		names := ProbeOpenAIModels(p.BaseURL, "lmstudio")
		if len(names) > 0 {
			fmt.Fprintln(out, "Найдены модели:")
			for i, name := range names {
				if i >= 12 {
					break
				}
				fmt.Fprintf(out, "  %d) %s\n", i+1, name)
			}
			fmt.Fprint(out, "Номер или имя модели: ")
			s := read()
			if k, err := strconv.Atoi(s); err == nil && k >= 1 && k <= len(names) {
				modelID = names[k-1]
			} else if s != "" {
				modelID = s
			} else {
				modelID = names[0]
			}
		} else {
			fmt.Fprintf(out, "LM Studio не ответила. Имя модели [%s]: ", p.ModelID)
			if s := read(); s != "" {
				modelID = s
			}
		}
	}

	if p.ID == "custom" {
		fmt.Fprint(out, "Base URL (например http://127.0.0.1:8000/v1): ")
		if s := read(); s != "" {
			baseURL = s
		}
		fmt.Fprint(out, "ID модели: ")
		if s := read(); s != "" {
			modelID = s
		}
	}

	if p.Local && p.ID != "custom" {
		return Apply(cfg, p, "", modelID, baseURL)
	}
	return askKeyAndApply(cfg, p, modelID, baseURL, sc, out)
}

func askKeyAndApply(cfg config.Config, p Provider, modelID, baseURL string, sc *bufio.Scanner, out io.Writer) (config.Config, error) {
	read := func() string {
		if !sc.Scan() {
			return ""
		}
		return strings.TrimSpace(sc.Text())
	}
	def := p.Def()
	if modelID != "" {
		def.Model = modelID
	}
	if baseURL != "" {
		def.BaseURL = baseURL
	}
	have := cfg
	have.ModelDefs = cloneDefs(cfg.ModelDefs)
	if have.ModelDefs == nil {
		have.ModelDefs = map[string]config.ModelDef{}
	}
	have.ModelDefs[p.ID] = def
	have.Model = p.ID
	existing := have.ResolveAPIKey(def)

	fmt.Fprintln(out)
	if p.KeyURL != "" {
		fmt.Fprintf(out, "Ключ API берётся здесь: %s\n", p.KeyURL)
	}
	if existing != "" {
		fmt.Fprintln(out, "Ключ уже найден в конфиге или переменной среды.")
		fmt.Fprint(out, "Новый ключ (Enter — оставить текущий): ")
	} else {
		fmt.Fprint(out, "Вставь API-ключ и нажми Enter: ")
	}
	key := read()
	if key == "" && existing == "" && !IsLocalURL(baseURL) {
		fmt.Fprintln(out, "Без ключа облако не заработает. Можно задать его позже: sbuild setup")
	}
	return Apply(cfg, p, key, modelID, baseURL)
}

func cloneDefs(in map[string]config.ModelDef) map[string]config.ModelDef {
	if in == nil {
		return nil
	}
	out := make(map[string]config.ModelDef, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
