# nlsh zsh integration:
#   - "? <what you want>" + Enter replaces the line with a suggested command.
#   - While a suggestion is shown, "? <change>" + Enter refines it in place.
#   - After a command fails, "? fix" + Enter suggests a corrected command.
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

typeset -g _nlsh_original='' _nlsh_risk='' _nlsh_reply='' _nlsh_kind=''
typeset -gi _nlsh_active=0
# Requests and the commands suggested for them, oldest first, so "? <change>"
# can refine the shown suggestion. Only set while a suggestion (not an
# explanation) is shown.
typeset -ga _nlsh_hist_reqs _nlsh_hist_cmds
# The last command line the shell ran and its exit status, for "? fix".
typeset -g _nlsh_pending_cmd='' _nlsh_last_cmd=''
typeset -gi _nlsh_last_status=0
# 1 while the suggestion on screen came from "? fix" (those aren't learned).
typeset -gi _nlsh_is_fix=0
# 1 once the line was cleared (e.g. Ctrl+U) while a suggestion was shown.
# "? <change>" still refines it, but any other line is the user's own: it is
# run as typed, with no danger prompt, and not learned under the request.
typeset -gi _nlsh_cleared=0
# The command that was put on screen, the history line it is on, and the line
# as last drawn.
typeset -g _nlsh_cmd='' _nlsh_line=''
typeset -gi _nlsh_histno=0
# Dangerous commands shown but not confirmed yet, and edited versions of them
# that left the line. They need "y" however they come back: undo, yank,
# push-line, history, ... Kept across prompts.
typeset -ga _nlsh_held_cmds _nlsh_held_lines

_nlsh_reset() {
  _nlsh_active=0
  _nlsh_original=''
  _nlsh_risk=''
  _nlsh_kind=''
  _nlsh_is_fix=0
  _nlsh_cleared=0
  _nlsh_cmd=''
  _nlsh_line=''
  _nlsh_hist_reqs=()
  _nlsh_hist_cmds=()
  region_highlight=("${(@)region_highlight:#*nlsh*}")
}

# Throw away keys typed while waiting for the model, so an impatient extra
# Enter can't run a command the user hasn't seen yet.
_nlsh_drain_typeahead() {
  emulate -L zsh
  local _k
  while builtin read -t 0 -k 1 -s _k; do :; done
}

# Ask for a "y" and succeed only if that is the answer. Everything that
# arrives together with the first key (an arrow key, a pasted word) is read as
# one answer, so the rest of it can't end up on the command line.
_nlsh_confirm() {
  emulate -L zsh
  local key answer=''
  _nlsh_drain_typeahead   # before the prompt, so keys typed after seeing it count
  zle -M 'nlsh: DANGER. Run this command? [y/N]'
  zle -R
  builtin read -k 1 -s answer || return 1
  while builtin read -t 0.05 -k 1 -s key; do answer+=$key; done
  answer=${answer//[$'\r\n']/}
  [[ ${(L)answer} == y || ${(L)answer} == yes ]]
}

# Remember $1 in the array named $2, newest last, without duplicates.
_nlsh_hold() {
  emulate -L zsh
  [[ $1 == *[![:space:]]* ]] || return 0
  local -a held=("${(@P)2}")
  held=("${(@)held:#$1}" "$1")
  held=("${(@)held:#}")
  (( $#held > 20 )) && held=("${(@)held[-20,-1]}")
  set -A $2 "${held[@]}"
}

# Succeed if line $1 has an unconfirmed dangerous command in it.
_nlsh_is_held() {
  emulate -L zsh
  local c
  for c in "${_nlsh_held_cmds[@]}"; do
    [[ -n $c && $1 == *"$c"* ]] && return 0
  done
  for c in "${_nlsh_held_lines[@]}"; do
    [[ -n $c && $1 == "$c" ]] && return 0
  done
  return 1
}

# Forget the unconfirmed commands found in line $1.
_nlsh_release() {
  emulate -L zsh
  local c
  local -a keep
  for c in "${_nlsh_held_cmds[@]}"; do [[ -n $c && $1 != *"$c"* ]] && keep+=("$c"); done
  _nlsh_held_cmds=("${keep[@]}")
  keep=()
  for c in "${_nlsh_held_lines[@]}"; do [[ -n $c && $1 != "$c" ]] && keep+=("$c"); done
  _nlsh_held_lines=("${keep[@]}")
}

# Succeed if the line is the user's own and not the suggestion on screen: it
# was typed after clearing the suggestion, or is another history line.
_nlsh_own_line() {
  emulate -L zsh
  (( _nlsh_cleared || HISTNO != _nlsh_histno )) || return 1
  [[ -z $_nlsh_cmd || $BUFFER != *"$_nlsh_cmd"* ]]
}

_nlsh_call() {
  emulate -L zsh
  local errfile out rc err
  _nlsh_reply=''
  errfile=$(command mktemp "${${TMPDIR:-/tmp}%/}/nlsh.err.XXXXXX") || {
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

# Set $REPLY to the program the command line in $1 starts with, skipping
# variable assignments and wrappers like env or nohup. Empty if none is found
# or the command starts with sudo or doas.
_nlsh_first_word() {
  setopt localoptions extendedglob
  REPLY=''
  local w wrapper='' skip=0
  local -a words=(${(z)1})
  for w in $words; do
    if (( skip )); then skip=0; continue; fi
    # Subshells, groups and negation: the command follows.
    [[ $w == ('('|'{'|'!') ]] && continue
    # Wrapper flags that take a separate argument, e.g. nice -n 10, env -u VAR.
    if [[ $wrapper == nice && $w == -n ]] || [[ $wrapper == env && $w == -(u|C|S) ]]; then
      skip=1
      continue
    fi
    [[ $w == [[:alpha:]_][[:alnum:]_]#=* ]] && continue
    # sudo and doas run with their own PATH and take flags with arguments,
    # so what follows them isn't checked.
    [[ $w == (sudo|doas) ]] && return
    if [[ $w == (env|nohup|time|command|builtin|exec|noglob|nice) ]]; then
      wrapper=$w
      continue
    fi
    [[ $w == -* ]] && continue   # flags of those wrappers, e.g. env -i
    REPLY=${(Q)w}
    return
  done
}

# Set $REPLY to a warning if the command in $1 starts with something this
# shell can't run (not a command on PATH, alias, function, builtin or keyword).
_nlsh_check_installed() {
  emulate -L zsh
  REPLY=''
  _nlsh_first_word "$1"
  local w=$REPLY
  REPLY=''
  [[ -z $w || $w == */* ]] && return   # paths are left to the shell
  builtin whence -- "$w" >/dev/null 2>&1 && return
  local shown=${w//[[:cntrl:]]/}
  (( $#shown > 40 )) && shown="${shown[1,39]}…"
  REPLY="warning: \"$shown\" is not installed (not found on PATH)"
}

_nlsh_present() {
  local orig=$1 cmd=$2 explain=$3 risk=$4 replace_buf=$5 warn=$6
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
  _nlsh_cleared=0
  _nlsh_risk=$risk
  if (( replace_buf )); then
    BUFFER=$cmd
    CURSOR=$#BUFFER
  fi
  _nlsh_cmd=$cmd
  _nlsh_line=$BUFFER
  _nlsh_histno=$HISTNO
  [[ $risk == danger ]] && _nlsh_hold "$cmd" _nlsh_held_cmds

  region_highlight=("${(@)region_highlight:#*nlsh*}")
  [[ -n $color ]] && region_highlight+=("0 $#BUFFER $color memo=nlsh")

  local keys='Enter: run   Esc: cancel   (or edit it first)'
  [[ $risk == danger ]] && keys='Enter, then y: run   Esc: cancel   (or edit it first)'
  local msg="[$tag] $explain"
  [[ -n $warn ]] && msg+=$'\n'"nlsh: $warn"
  zle -M "$msg"$'\n'"$keys"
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
  _nlsh_kind=explain
  _nlsh_hist_reqs=()
  _nlsh_hist_cmds=()
}

# Ask for a suggestion for $1 and show it. $2 is the line Esc brings back.
# When $3 is 1, $1 refines the suggestion on screen: the earlier requests and
# commands go along as history, and Esc still brings back the first request.
_nlsh_run_suggest() {
  local query=$1 orig=$2 refine=$3
  local -a hist
  local i
  if (( refine )); then
    for i in {1..$#_nlsh_hist_reqs}; do
      hist+=(--prev-request "$_nlsh_hist_reqs[i]" --prev-command "$_nlsh_hist_cmds[i]")
    done
    zle -M "nlsh: refining with \"$query\"..."
  else
    zle -M "nlsh: thinking about \"$query\"..."
  fi
  zle -R

  _nlsh_call suggest --format=zsh "${hist[@]}" -- "$query" || return 1
  _nlsh_show_suggestion "$orig" "$refine" "$query"
}

# Validate a suggestion in $_nlsh_reply and show it. $1 is the line Esc brings
# back, $2 is 1 for a refinement, and $3 is the request recorded in the refine
# history.
_nlsh_show_suggestion() {
  local orig=$1 refine=$2 query=$3
  local -a parts
  parts=("${(@0)_nlsh_reply}")
  if (( $#parts != 3 )); then
    zle -M "nlsh: unexpected output format (got $#parts fields, want 3)"
    return 1
  fi
  local cmd=$parts[1] explain=$parts[2] risk=$parts[3]

  if [[ $risk != (safe|caution|danger) ]]; then
    zle -M 'nlsh: unexpected risk level'
    return 1
  fi

  local cmd_check=${cmd//[$'\n\t']/}
  if [[ $cmd_check == *[[:cntrl:]]* || $explain == *[[:cntrl:]]* ]]; then
    zle -M 'nlsh: rejected output containing control characters'
    return 1
  fi

  if [[ -z $cmd ]]; then
    zle -M "nlsh: ${explain:-no command suggested}"
    return 1
  fi

  local -a reqs cmds
  if (( refine )); then
    reqs=("${_nlsh_hist_reqs[@]}") cmds=("${_nlsh_hist_cmds[@]}")
  fi
  local REPLY
  _nlsh_check_installed "$cmd"
  _nlsh_present "$orig" "$cmd" "$explain" "$risk" 1 "$REPLY"
  (( refine )) || _nlsh_is_fix=0
  _nlsh_kind=suggest
  _nlsh_hist_reqs=("${reqs[@]}" "$query")
  _nlsh_hist_cmds=("${cmds[@]}" "$cmd")
}

# Ask for a corrected version of the last command, which failed. A refinement
# afterwards sees the failed command and its exit status as the first request.
_nlsh_run_fix() {
  local orig=$1
  if [[ -z $_nlsh_last_cmd ]]; then
    zle -M 'nlsh: no previous command to fix'
    return 1
  fi
  if (( _nlsh_last_status == 0 )); then
    zle -M 'nlsh: the last command succeeded, nothing to fix'
    return 1
  fi
  local shown=${_nlsh_last_cmd//[[:cntrl:]]/ }
  (( $#shown > 60 )) && shown="${shown[1,59]}…"
  zle -M "nlsh: fixing \"$shown\" (exit $_nlsh_last_status)..."
  zle -R

  _nlsh_call fix --format=zsh --status="$_nlsh_last_status" -- "$_nlsh_last_cmd" || return 1
  local reply=$_nlsh_reply
  # The exact fix request (failed command quoted as untrusted data, secrets
  # redacted), so a later refinement sends the same framing.
  local fixreq
  fixreq=$(NLSH_SHELL=zsh command $NLSH_BIN fix --print-request --status="$_nlsh_last_status" -- "$_nlsh_last_cmd" 2>/dev/null) ||
    fixreq="Fix my previous command, which failed (exit status $_nlsh_last_status): $_nlsh_last_cmd"
  _nlsh_reply=$reply
  _nlsh_show_suggestion "$orig" 0 "$fixreq" || return 1
  _nlsh_is_fix=1
}

# Record an accepted suggestion ($2), rated $3, for the request chain ($1) in
# the local history, in the background so Enter isn't slowed down. nlsh itself
# skips dangerous commands and honours "learn": false.
_nlsh_learn() {
  NLSH_SHELL=zsh command $NLSH_BIN learn --request "$1" --risk "$3" -- "$2" >/dev/null 2>&1 &!
}

# Keep track of the line while a suggestion is shown: note when it is emptied,
# and when the suggestion comes back after that.
_nlsh_note_clear() {
  emulate -L zsh
  (( _nlsh_active )) || return 0
  if [[ -z $BUFFER ]]; then
    if (( ! _nlsh_cleared )); then
      # An edited dangerous suggestion can still come back (yank, get-line).
      [[ $_nlsh_risk == danger ]] && ! _nlsh_own_line && _nlsh_hold "$_nlsh_line" _nlsh_held_lines
      _nlsh_cleared=1
    fi
    return 0
  fi
  if (( _nlsh_cleared )); then
    if [[ -n $_nlsh_cmd && $BUFFER == *"$_nlsh_cmd"* ]]; then
      _nlsh_cleared=0
    else
      # It can also come back as edited, or just a part of it.
      case ${LASTWIDGET:-} in
        undo|redo|vi-undo-change|yank|yank-pop|vi-put-*)
          [[ $BUFFER == "$_nlsh_line" || $_nlsh_cmd == *"$BUFFER"* ]] && _nlsh_cleared=0 ;;
      esac
    fi
  fi
  (( _nlsh_cleared || HISTNO != _nlsh_histno )) || _nlsh_line=$BUFFER
  return 0
}

# Line-clearing and line-pushing widgets note the clear right away, even when
# keys arrive faster than the line is redrawn.
_nlsh_clear_widget() {
  emulate -L zsh
  _nlsh_note_clear
  zle .$WIDGET
  _nlsh_note_clear
}

# Strip leading and trailing whitespace from $1 into $REPLY.
_nlsh_trim() {
  REPLY=${1#"${1%%[![:space:]]*}"}
  REPLY=${REPLY%"${REPLY##*[![:space:]]}"}
}

# Runs for Enter and for the other widgets that accept the line, so none of
# them gets around the confirmation.
_nlsh_accept_line() {
  emulate -L zsh
  if [[ $BUFFER == '??'* ]]; then
    local REPLY
    _nlsh_trim "${BUFFER#\?\?}"
    local cmd=$REPLY
    if [[ -z $cmd ]]; then
      zle -M 'nlsh: type a command after "??", e.g.  ?? rm -rf ./build'
      return
    fi
    local orig=$BUFFER
    (( _nlsh_active )) && orig=$_nlsh_original
    _nlsh_run_explain "$cmd" "$orig" 1
    return
  fi

  if [[ $BUFFER == '?'* ]]; then
    local REPLY
    _nlsh_trim "${BUFFER#\?}"
    local query=$REPLY
    # "? <change>" while a suggestion is shown refines that suggestion.
    local refine=0
    (( _nlsh_active )) && [[ $_nlsh_kind == suggest ]] && (( $#_nlsh_hist_reqs )) && refine=1
    if [[ -z $query ]]; then
      if (( refine )); then
        zle -M 'nlsh: type a change after "?", e.g.  ? only .go files'
      else
        zle -M 'nlsh: type a request after "?", e.g.  ? show the 5 biggest files here'
      fi
      return
    fi
    if (( refine )); then
      _nlsh_run_suggest "$query" "$_nlsh_original" 1
    elif [[ ${(L)query} == fix ]]; then
      _nlsh_run_fix "$BUFFER"
    else
      _nlsh_run_suggest "$query" "$BUFFER" 0
    fi
    return
  fi

  # A line typed after clearing the suggestion, or another line from history,
  # is the user's own command.
  _nlsh_note_clear
  (( _nlsh_active )) && _nlsh_own_line && _nlsh_reset

  local accept=accept-line
  case $WIDGET in
    accept-and-hold|accept-line-and-down-history|accept-and-infer-next-history) accept=$WIDGET ;;
  esac

  # Dangerous suggestions need an explicit "y" on top of Enter.
  local danger=0
  (( _nlsh_active )) && [[ $_nlsh_risk == danger ]] && danger=1
  _nlsh_is_held "$BUFFER" && danger=1
  if (( danger )); then
    if ! _nlsh_confirm; then
      local msg='nlsh: not run. Enter to try again'
      (( _nlsh_active )) && msg+=', Esc to get your request back'
      zle -M "$msg."
      return
    fi
    _nlsh_release "$BUFFER"
    # The line comes back on the next prompt, where it needs its own "y".
    [[ $accept == accept-and-hold ]] && _nlsh_hold "$BUFFER" _nlsh_held_lines
  fi

  # Running a suggestion (possibly edited) teaches nlsh the user's habits,
  # unless it is a dangerous one.
  if (( _nlsh_active && ! danger && ! _nlsh_is_fix && $#_nlsh_hist_reqs )) && [[ $_nlsh_kind == suggest ]]; then
    _nlsh_learn "${(j:; :)_nlsh_hist_reqs}" "$BUFFER" "$_nlsh_risk"
  fi

  _nlsh_reset
  zle .$accept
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
    # Explaining a typed line and cancelling gives back the user's own line.
    [[ $BUFFER == "$_nlsh_cmd" ]] && _nlsh_release "$BUFFER"
    _nlsh_reset
    zle -M 'nlsh: cancelled'
  elif [[ $KEYMAP == viins ]]; then
    zle vi-cmd-mode
  fi
}

_nlsh_line_init() { _nlsh_reset }

# Remember each command line the shell runs and its exit status, for "? fix".
# Lines nlsh handles itself ("? ...", "?? ...") never run, so they are skipped.
_nlsh_preexec() { _nlsh_pending_cmd=$1 }
_nlsh_precmd() {
  local st=$?
  [[ -n $_nlsh_pending_cmd ]] || return 0
  _nlsh_last_cmd=$_nlsh_pending_cmd
  _nlsh_last_status=$st
  _nlsh_pending_cmd=''
}

zle -N accept-line _nlsh_accept_line
zle -N accept-and-hold _nlsh_accept_line
zle -N accept-line-and-down-history _nlsh_accept_line
zle -N accept-and-infer-next-history _nlsh_accept_line
zle -N _nlsh_explain
zle -N _nlsh_escape
autoload -Uz add-zle-hook-widget
add-zle-hook-widget line-init _nlsh_line_init
add-zle-hook-widget line-pre-redraw _nlsh_note_clear
zle -N kill-whole-line _nlsh_clear_widget
zle -N backward-kill-line _nlsh_clear_widget
zle -N kill-buffer _nlsh_clear_widget
zle -N push-line _nlsh_clear_widget
zle -N push-line-or-edit _nlsh_clear_widget
zle -N push-input _nlsh_clear_widget
autoload -Uz add-zsh-hook
add-zsh-hook preexec _nlsh_preexec
# First in line, so $? is still the command's status and not another hook's.
precmd_functions=(_nlsh_precmd ${precmd_functions:#_nlsh_precmd})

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
