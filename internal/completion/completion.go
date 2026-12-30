// Package completion renders static shell completion scripts. A script starts
// no program and reads nothing except file names.
package completion

import (
	"fmt"
	"slices"
	"strings"
)

// Item is a command with its explanation.
type Item struct {
	Name    string
	Summary string
}

// Option is one option of a command.
type Option struct {
	Names      []string
	Summary    string
	TakesValue bool
	// Path selects file names, Values a fixed set, and neither no suggestion.
	Path   bool
	Values []string
}

// Topic is one command or command group. Name uses dots, such as
// "doctor.template"; the program itself is "ainfra".
type Topic struct {
	Name     string
	Commands []Item
	Options  []Option
	Path     bool
	Values   []string
}

const root = "ainfra"

// Shells returns the supported shells.
func Shells() []string { return []string{"bash", "zsh", "fish"} }

// Script renders the completion script for one shell.
func Script(shell string, topics []Topic) (string, error) {
	switch shell {
	case "bash":
		return bash(topics), nil
	case "zsh":
		return zsh(topics), nil
	case "fish":
		return fish(topics), nil
	default:
		return "", fmt.Errorf("unsupported shell %q; use %s", shell, strings.Join(Shells(), ", "))
	}
}

// valued lists every option that takes a value once, with its suggestion.
func valued(topics []Topic) []Option {
	var found []Option
	for _, topic := range topics {
		for _, option := range topic.Options {
			if !option.TakesValue {
				continue
			}
			index := slices.IndexFunc(found, func(known Option) bool {
				return slices.Equal(known.Names, option.Names)
			})
			if index < 0 {
				found = append(found, option)
			} else if option.Path {
				found[index] = option
			}
		}
	}
	slices.SortFunc(found, func(left, right Option) int { return strings.Compare(left.Names[0], right.Names[0]) })
	return found
}

// transitions renders the case branches that follow a command word.
func transitions(topics []Topic, indent string) string {
	var text strings.Builder
	for _, topic := range topics {
		for _, command := range topic.Commands {
			next := command.Name
			if topic.Name != root {
				next = topic.Name + "." + command.Name
			}
			if next == "help" {
				continue // The words after help name another command.
			}
			fmt.Fprintf(&text, "%s'%s %s') topic=%s ;;\n", indent, topic.Name, command.Name, next)
		}
	}
	return text.String()
}

func valueNames(options []Option) string {
	names := []string{}
	for _, option := range options {
		names = append(names, option.Names...)
	}
	return strings.Join(names, "|")
}

func optionNames(options []Option) []string {
	var names []string
	for _, option := range options {
		names = append(names, option.Names...)
	}
	return names
}

func bash(topics []Topic) string {
	options := valued(topics)
	var text strings.Builder
	text.WriteString(`# bash completion for ainfra
_ainfra() {
  local cur=${COMP_WORDS[COMP_CWORD]} topic=ainfra option='' word index
  local words='' options='' files='' line
  COMPREPLY=()
  for ((index = 1; index < COMP_CWORD; index++)); do
    word=${COMP_WORDS[index]}
    if [[ -n $option ]]; then
      [[ $word == '=' ]] || option=''
      continue
    fi
    case $word in
`)
	fmt.Fprintf(&text, "      %s) option=$word ;;\n", valueNames(options))
	text.WriteString("      -*) ;;\n      *)\n        case \"$topic $word\" in\n")
	text.WriteString(transitions(topics, "          "))
	text.WriteString(`        esac
        ;;
    esac
  done
  [[ $cur == '=' ]] && cur=''
  if [[ -n $option ]]; then
    case $option in
`)
	for _, option := range options {
		switch {
		case option.Path:
			fmt.Fprintf(&text, "      %s) files=1 ;;\n", strings.Join(option.Names, "|"))
		case len(option.Values) > 0:
			fmt.Fprintf(&text, "      %s) words='%s' ;;\n", strings.Join(option.Names, "|"), strings.Join(option.Values, " "))
		}
	}
	text.WriteString("    esac\n  else\n    case $topic in\n")
	for _, topic := range topics {
		fmt.Fprintf(&text, "      %s)\n        options='%s'\n", topic.Name, strings.Join(optionNames(topic.Options), " "))
		var words []string
		for _, command := range topic.Commands {
			words = append(words, command.Name)
		}
		if words = append(words, topic.Values...); len(words) > 0 {
			fmt.Fprintf(&text, "        words='%s'\n", strings.Join(words, " "))
		}
		if topic.Path {
			text.WriteString("        files=1\n")
		}
		text.WriteString("        ;;\n")
	}
	text.WriteString(`    esac
    if [[ $cur == -* ]]; then
      words=$options
      files=''
    fi
  fi
  if [[ -n $files ]]; then
    compopt -o filenames 2>/dev/null
    while IFS= read -r line; do
      COMPREPLY+=("$line")
    done < <(compgen -f -- "$cur")
  else
    while IFS= read -r line; do
      COMPREPLY+=("$line")
    done < <(compgen -W "$words" -- "$cur")
  fi
}
complete -F _ainfra ainfra
`)
	return text.String()
}

func zsh(topics []Topic) string {
	options := valued(topics)
	var text strings.Builder
	text.WriteString(`#compdef ainfra
# zsh completion for ainfra
_ainfra() {
  local topic=ainfra option='' word files=''
  local -a commands options values
  for word in "${(@)words[2,CURRENT-1]}"; do
    if [[ -n $option ]]; then
      option=''
      continue
    fi
    case $word in
`)
	fmt.Fprintf(&text, "      %s) option=$word ;;\n", valueNames(options))
	text.WriteString("      -*) ;;\n      *)\n        case \"$topic $word\" in\n")
	text.WriteString(transitions(topics, "          "))
	text.WriteString(`        esac
        ;;
    esac
  done
  if [[ $PREFIX == --*=* ]]; then
    option=${PREFIX%%=*}
    compset -P '*='
  fi
  if [[ -n $option ]]; then
    case $option in
`)
	for _, option := range options {
		switch {
		case option.Path:
			fmt.Fprintf(&text, "      %s) _files ;;\n", strings.Join(option.Names, "|"))
		case len(option.Values) > 0:
			fmt.Fprintf(&text, "      %s) compadd -- %s ;;\n", strings.Join(option.Names, "|"), strings.Join(option.Values, " "))
		}
	}
	text.WriteString("    esac\n    return\n  fi\n  case $topic in\n")
	for _, topic := range topics {
		fmt.Fprintf(&text, "    %s)\n      options=(\n", topic.Name)
		for _, option := range topic.Options {
			for _, name := range option.Names {
				fmt.Fprintf(&text, "        %s\n", posixQuote(name+":"+option.Summary))
			}
		}
		text.WriteString("      )\n")
		if len(topic.Commands) > 0 {
			text.WriteString("      commands=(\n")
			for _, command := range topic.Commands {
				fmt.Fprintf(&text, "        %s\n", posixQuote(command.Name+":"+command.Summary))
			}
			text.WriteString("      )\n")
		}
		if len(topic.Values) > 0 {
			fmt.Fprintf(&text, "      values=(%s)\n", strings.Join(topic.Values, " "))
		}
		if topic.Path {
			text.WriteString("      files=1\n")
		}
		text.WriteString("      ;;\n")
	}
	text.WriteString(`  esac
  if [[ $PREFIX == -* ]]; then
    _describe -o option options
  elif (( $#commands )); then
    _describe command commands
  elif (( $#values )); then
    compadd -- $values
  elif [[ -n $files ]]; then
    _files
  fi
}
if [[ $funcstack[1] == _ainfra ]]; then
  _ainfra "$@"
else
  compdef _ainfra ainfra
fi
`)
	return text.String()
}

func fish(topics []Topic) string {
	var text strings.Builder
	text.WriteString(`# fish completion for ainfra
function __ainfra_at
    set -l topic ainfra
    set -l option ''
    set -l tokens (commandline -opc)
    for word in $tokens[2..-1]
        if test -n "$option"
            set option ''
            continue
        end
        switch $word
`)
	fmt.Fprintf(&text, "            case %s\n                set option $word\n",
		strings.ReplaceAll(valueNames(valued(topics)), "|", " "))
	text.WriteString("            case '-*'\n            case '*'\n                switch \"$topic $word\"\n")
	for _, topic := range topics {
		for _, command := range topic.Commands {
			next := topic.Name + "." + command.Name
			if topic.Name == root {
				next = command.Name
			}
			if next != "help" {
				fmt.Fprintf(&text, "                    case '%s %s'\n                        set topic %s\n",
					topic.Name, command.Name, next)
			}
		}
	}
	text.WriteString("                end\n        end\n    end\n    test $topic = $argv[1]\nend\ncomplete -c ainfra -e\ncomplete -c ainfra -f\n")
	for _, topic := range topics {
		prefix := "complete -c ainfra -n '__ainfra_at " + topic.Name + "'"
		for _, command := range topic.Commands {
			fmt.Fprintf(&text, "%s -a %s -d %s\n", prefix, command.Name, fishQuote(command.Summary))
		}
		if len(topic.Values) > 0 {
			fmt.Fprintf(&text, "%s -a %s\n", prefix, fishQuote(strings.Join(topic.Values, " ")))
		}
		if topic.Path {
			text.WriteString(prefix + " -F\n")
		}
		for _, option := range topic.Options {
			text.WriteString(prefix)
			for _, name := range option.Names {
				switch {
				case strings.HasPrefix(name, "--"):
					text.WriteString(" -l " + name[2:])
				case len(name) == 2:
					text.WriteString(" -s " + name[1:])
				default:
					text.WriteString(" -o " + name[1:])
				}
			}
			switch {
			case option.Path:
				text.WriteString(" -r -F")
			case option.TakesValue:
				text.WriteString(" -x")
				if len(option.Values) > 0 {
					text.WriteString(" -a " + fishQuote(strings.Join(option.Values, " ")))
				}
			}
			text.WriteString(" -d " + fishQuote(option.Summary) + "\n")
		}
	}
	return text.String()
}

func posixQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func fishQuote(value string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(value) + "'"
}
