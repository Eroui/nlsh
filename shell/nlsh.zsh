# nlsh zsh integration:
#   - "? <what you want>" + Enter replaces the line with a suggested command.
#   - "?? <command>" + Enter (or Ctrl+X ? on any typed line) explains it and
#     flags its risk.
# Enter runs it, Esc cancels (restores your original line). Nothing runs on its own.
#
# Enable by adding this to ~/.zshrc:
#   source /path/to/terminal/shell/nlsh.zsh

[[ -o interactive ]] || return 0

# Find the binary: $NLSH_BIN, then ../bin/nlsh next to this file, then PATH.
if [[ -z $NLSH_BIN ]]; then
  typeset -g NLSH_BIN=${${(%):-%x}:A:h:h}/bin/nlsh
  [[ -x $NLSH_BIN ]] || NLSH_BIN=nlsh
fi

typeset -g _nlsh_original='' _nlsh_risk='' _nlsh_reply=''
typeset -gi _nlsh_active=0

_nlsh_reset() {
  _nlsh_active=0
  _nlsh_original=''
  _nlsh_risk=''
  region_highlight=("${(@)region_highlight:#*nlsh*}")
}

# Throw away keys typed while waiting for the model, so an impatient extra
# Enter can't run a command the user hasn't seen yet.
_nlsh_drain_typeahead() {
  local _k
  while read -t 0 -k 1 -s _k; do :; done
}

_nlsh_call() {
  local errfile out rc err
  _nlsh_reply=''
  errfile=$(mktemp "${${TMPDIR:-/tmp}%/}/nlsh.err.XXXXXX") || {
    zle -M 'nlsh: failed to create temp file'
    return 1
  }
  {
    out=$(NLSH_SHELL=zsh command $NLSH_BIN "$@" 2>"$errfile")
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
    return 1
  fi
  _nlsh_reply=$out
  return 0
}

_nlsh_present() {
  local orig=$1 cmd=$2 explain=$3 risk=$4 replace_buf=$5
  local tag color
  case $risk in
    danger)  tag='DANGER'; color='fg=red,bold' ;;
    caution) tag='caution'; color='fg=yellow' ;;
    safe)    tag='safe'; color='' ;;
    *)       zle -M 'nlsh: unexpected risk level'; return 1 ;;
  esac

  _nlsh_drain_typeahead
  _nlsh_original=$orig
  _nlsh_active=1
  _nlsh_risk=$risk
  if (( replace_buf )); then
    BUFFER=$cmd
    CURSOR=$#BUFFER
  fi

  region_highlight=("${(@)region_highlight:#*nlsh*}")
  [[ -n $color ]] && region_highlight+=("0 $#BUFFER $color memo=nlsh")

  local keys='Enter: run   Esc: cancel   (or edit it first)'
  [[ $risk == danger ]] && keys='Enter, then y: run   Esc: cancel   (or edit it first)'
  zle -M "[$tag] $explain"$'\n'"$keys"
}

_nlsh_run_explain() {
  local cmd=$1 orig=$2 replace_buf=$3
  zle -M "nlsh: explaining \"$cmd\"..."
  zle -R

  _nlsh_call explain --format=zsh -- "$cmd" || return 1

  local -a parts
  parts=("${(@0)_nlsh_reply}")
  if (( $#parts != 2 )); then
    zle -M "nlsh: unexpected output format (got $#parts fields, want 2)"
    return 1
  fi
  local explain=$parts[1] risk=$parts[2]

  if [[ $risk != (safe|caution|danger) ]]; then
    zle -M 'nlsh: unexpected risk level'
    return 1
  fi
  if [[ -z $explain || $explain == *[[:cntrl:]]* ]]; then
    if [[ $explain == *[[:cntrl:]]* ]]; then
      zle -M 'nlsh: rejected output containing control characters'
    else
      zle -M 'nlsh: empty explanation'
    fi
    return 1
  fi

  _nlsh_present "$orig" "$cmd" "$explain" "$risk" "$replace_buf"
}

# Strip leading and trailing whitespace from $1 into $REPLY.
_nlsh_trim() {
  REPLY=${1#"${1%%[![:space:]]*}"}
  REPLY=${REPLY%"${REPLY##*[![:space:]]}"}
}

_nlsh_accept_line() {
  if (( ! _nlsh_active )) && [[ $BUFFER == '??'* ]]; then
    local REPLY
    _nlsh_trim "${BUFFER#\?\?}"
    local cmd=$REPLY
    if [[ -z $cmd ]]; then
      zle -M 'nlsh: type a command after "??", e.g.  ?? rm -rf ./build'
      return
    fi
    _nlsh_run_explain "$cmd" "$BUFFER" 1
    return
  fi

  if (( ! _nlsh_active )) && [[ $BUFFER == '?'* ]]; then
    local REPLY
    _nlsh_trim "${BUFFER#\?}"
    local query=$REPLY
    if [[ -z $query ]]; then
      zle -M 'nlsh: type a request after "?", e.g.  ? show the 5 biggest files here'
      return
    fi

    zle -M "nlsh: thinking about \"$query\"..."
    zle -R

    _nlsh_call suggest --format=zsh -- "$query" || return

    local -a parts
    parts=("${(@0)_nlsh_reply}")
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

    _nlsh_present "$BUFFER" "$cmd" "$explain" "$risk" 1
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

_nlsh_explain() {
  local orig=$BUFFER
  (( _nlsh_active )) && orig=$_nlsh_original
  local raw=$BUFFER replace_buf=0
  if [[ $BUFFER == '??'* ]]; then
    raw=${BUFFER#\?\?}
    replace_buf=1
  fi
  local REPLY
  _nlsh_trim "$raw"
  local cmd=$REPLY
  if [[ -z $cmd ]]; then
    zle -M 'nlsh: type a command first to explain it'
    return
  fi
  _nlsh_run_explain "$cmd" "$orig" "$replace_buf"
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
zle -N _nlsh_explain
zle -N _nlsh_escape
autoload -Uz add-zle-hook-widget
add-zle-hook-widget line-init _nlsh_line_init

# Bare Esc. zsh waits $KEYTIMEOUT (default 0.4s) to tell it apart from
# Esc-prefixed keys like arrows or Alt+b, so those keep working.
bindkey -M emacs '^[' _nlsh_escape
bindkey -M viins '^[' _nlsh_escape

# Default key binding to explain the current buffer without touching it.
# Override with NLSH_EXPLAIN_KEY (set to "" to disable).
() {
  local key=${NLSH_EXPLAIN_KEY-'^X?'}
  [[ -n $key ]] || return
  bindkey -M emacs "$key" _nlsh_explain
  bindkey -M viins "$key" _nlsh_explain
}
