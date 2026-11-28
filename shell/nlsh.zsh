# nlsh zsh integration: type "? <what you want>" and press Enter.
# The line is replaced by a suggested command. Enter runs it, Esc cancels
# (puts your request back so you can rephrase). Nothing runs on its own.
#
# Enable by adding this to ~/.zshrc:
#   source /path/to/terminal/shell/nlsh.zsh

[[ -o interactive ]] || return 0

# Find the binary: $NLSH_BIN, then ../bin/nlsh next to this file, then PATH.
if [[ -z $NLSH_BIN ]]; then
  typeset -g NLSH_BIN=${${(%):-%x}:A:h:h}/bin/nlsh
  [[ -x $NLSH_BIN ]] || NLSH_BIN=nlsh
fi

typeset -g _nlsh_original='' _nlsh_risk=''
typeset -gi _nlsh_active=0

_nlsh_reset() {
  _nlsh_active=0
  _nlsh_original=''
  _nlsh_risk=''
  region_highlight=("${(@)region_highlight:#*nlsh*}")
}

# Throw away keys typed while waiting for the model, so an impatient extra
# Enter can't run a suggestion the user hasn't seen yet.
_nlsh_drain_typeahead() {
  local _k
  while read -t 0 -k 1 -s _k; do :; done
}

_nlsh_accept_line() {
  if (( ! _nlsh_active )) && [[ $BUFFER == '?'* ]]; then
    local query=${BUFFER#\?}
    query=${query#"${query%%[![:space:]]*}"}   # trim leading spaces
    if [[ -z ${query//[[:space:]]/} ]]; then
      zle -M 'nlsh: type a request after "?", e.g.  ? show the 5 biggest files here'
      return
    fi

    zle -M "nlsh: thinking about \"$query\"..."
    zle -R

    local errfile
    errfile=$(mktemp "${${TMPDIR:-/tmp}%/}/nlsh.err.XXXXXX") || {
      zle -M 'nlsh: failed to create temp file'
      return
    }
    local out rc err
    {
      out=$(NLSH_SHELL=zsh command $NLSH_BIN suggest --format=zsh -- "$query" 2>"$errfile")
      rc=$?
      err=$(<"$errfile")
    } always {
      command rm -f -- "$errfile"
    }
    if (( rc != 0 )); then
      local msg=${err:-${out:-nlsh: failed (exit $rc)}}
      msg=${msg//$'\r'/}
      msg=${msg//$'\n'/ }
      msg=${msg//[[:cntrl:]]/}
      zle -M "$msg"
      return
    fi

    local -a parts
    parts=("${(@0)out}")
    if (( $#parts != 3 )); then
      zle -M "nlsh: unexpected output format (got $#parts fields, want 3)"
      return
    fi
    local cmd=$parts[1] explain=$parts[2] risk=$parts[3]

    if [[ $risk != (safe|caution|danger) ]]; then
      zle -M 'nlsh: unexpected risk level'
      return
    fi

    local cmd_check=${cmd//[$'\n\t']/}
    if [[ $cmd_check == *[[:cntrl:]]* || $explain == *[[:cntrl:]]* ]]; then
      zle -M 'nlsh: rejected output containing control characters'
      return
    fi

    if [[ -z $cmd ]]; then
      zle -M "nlsh: ${explain:-no command suggested}"
      return
    fi

    _nlsh_drain_typeahead
    _nlsh_original=$BUFFER
    _nlsh_active=1
    _nlsh_risk=$risk
    BUFFER=$cmd
    CURSOR=$#BUFFER

    local tag color
    case $risk in
      danger)  tag='DANGER'; color='fg=red,bold' ;;
      caution) tag='caution'; color='fg=yellow' ;;
      safe)    tag='safe'; color='' ;;
      *)       zle -M 'nlsh: unexpected risk level'; return ;;
    esac
    region_highlight=("${(@)region_highlight:#*nlsh*}")
    [[ -n $color ]] && region_highlight+=("0 $#BUFFER $color memo=nlsh")

    local keys='Enter: run   Esc: cancel   (or edit it first)'
    [[ $risk == danger ]] && keys='Enter, then y: run   Esc: cancel   (or edit it first)'
    zle -M "[$tag] $explain"$'\n'"$keys"
    return
  fi

  # Dangerous suggestions need an explicit "y" on top of Enter.
  if (( _nlsh_active )) && [[ $_nlsh_risk == danger ]]; then
    _nlsh_drain_typeahead   # before the prompt, so keys typed after seeing it count
    zle -M 'nlsh: DANGER. Run this command? [y/N]'
    zle -R
    local key
    read -k 1 -s key
    if [[ $key != [yY] ]]; then
      zle -M 'nlsh: not run. Enter to try again, Esc to get your request back.'
      return
    fi
  fi

  _nlsh_reset
  zle .accept-line
}

_nlsh_escape() {
  if (( _nlsh_active )); then
    BUFFER=$_nlsh_original
    CURSOR=$#BUFFER
    _nlsh_reset
    zle -M 'nlsh: cancelled'
  elif [[ $KEYMAP == viins ]]; then
    zle vi-cmd-mode
  fi
}

_nlsh_line_init() { _nlsh_reset }

zle -N accept-line _nlsh_accept_line
zle -N _nlsh_escape
autoload -Uz add-zle-hook-widget
add-zle-hook-widget line-init _nlsh_line_init

# Bare Esc. zsh waits $KEYTIMEOUT (default 0.4s) to tell it apart from
# Esc-prefixed keys like arrows or Alt+b, so those keep working.
bindkey -M emacs '^[' _nlsh_escape
bindkey -M viins '^[' _nlsh_escape
