#!/bin/zsh -f
# Drives a real interactive zsh through a pseudo-terminal, using the real nlsh
# binary against a fake model server. Run: zsh test/widget_test.zsh
emulate -L zsh
zmodload zsh/zpty
typeset -F SECONDS   # so waits of less than a second are exact
root=${0:A:h:h}
port=$(( 20000 + RANDOM % 20000 ))
tmpdir=$(mktemp -d)
python3 -I $root/test/fake_model.py $port & srv=$!
trap 'kill $srv 2>/dev/null; zpty -d sh 2>/dev/null; rm -rf -- $tmpdir' EXIT
sleep 0.5

cat > $tmpdir/stderr_wrap.zsh <<'EOF'
#!/bin/zsh -f
print -u2 "warning: noisy stderr from model wrapper"
exec "$NLSH_REAL_BIN" "$@"
EOF
cat > $tmpdir/two_fields.sh <<'EOF'
#!/bin/sh
printf 'echo BAD_2_$((6*7))\0only two'
EOF
cat > $tmpdir/four_fields.sh <<'EOF'
#!/bin/sh
printf 'echo BAD_4_$((6*7))\0exp\0safe\0extra'
EOF
cat > $tmpdir/bad_risk.sh <<'EOF'
#!/bin/sh
printf 'echo BAD_RISK_$((6*7))\0exp\0bogus'
EOF
cat > $tmpdir/ctrl_cmd.sh <<'EOF'
#!/bin/sh
printf 'echo BAD_ESC_$((6*7))\033[31m\0exp\0safe'
EOF
cat > $tmpdir/explain_one_field.sh <<'EOF'
#!/bin/sh
printf 'only one'
EOF
cat > $tmpdir/explain_three_fields.sh <<'EOF'
#!/bin/sh
printf 'one\0two\0safe'
EOF
cat > $tmpdir/explain_bad_risk.sh <<'EOF'
#!/bin/sh
printf 'exp\0bogus'
EOF
cat > $tmpdir/explain_ctrl.sh <<'EOF'
#!/bin/sh
printf '\033[31mexp\0safe'
EOF
chmod +x $tmpdir/*

export NLSH_PROVIDER=ollama NLSH_BASE_URL=http://127.0.0.1:$port/v1 NLSH_NO_KEYCHAIN=1 NLSH_CONFIG=/nonexistent/x.json
export NLSH_BIN=$root/bin/nlsh NLSH_REAL_BIN=$root/bin/nlsh TERM=xterm-256color
export NLSH_HISTORY_FILE=$tmpdir/history.jsonl
fails=0

zpty sh zsh -f -i
# bindkey -e: emacs keys even when EDITOR/VISUAL name vi or vim.
zpty -w sh "PS1='READY> '; bindkey -e; source $root/shell/nlsh.zsh; cd $root"

run_sync() {
  zpty -w sh "$1; print -r -- SYNC_\$((10+1))"
  local buf='' chunk start=$SECONDS
  while (( SECONDS - start < 5 )); do
    if zpty -r -t sh chunk; then buf+=$chunk; else sleep 0.05; fi
    [[ $buf == *'SYNC_11'*'READY> '* ]] && return 0
  done
  print "FAIL - sync ($1)"; (( fails++ )); return 1
}

expect() {  # expect <label> <pattern>
  local buf='' chunk start=$SECONDS
  while (( SECONDS - start < 8 )); do
    if zpty -r -t sh chunk; then buf+=$chunk; else sleep 0.05; fi
    if [[ $buf == *"$2"* ]]; then print "ok   - $1"; return 0; fi
  done
  print "FAIL - $1"; print -r -- "  output was: ${(q+)buf[-400,-1]}"; (( fails++ )); return 1
}

expect_not() {  # expect_not <label> <pattern> <seconds>: pattern must NOT appear
  local buf='' chunk start=$SECONDS
  while (( SECONDS - start < $3 )); do
    if zpty -r -t sh chunk; then buf+=$chunk; else sleep 0.05; fi
    if [[ $buf == *"$2"* ]]; then
      print "FAIL - $1"; print -r -- "  output was: ${(q+)buf[-400,-1]}"; (( fails++ )); return 1
    fi
  done
  print "ok   - $1"
}

expect "shell started" 'READY> '

# 1. "? request" + Enter shows a suggestion, Enter again runs it.
zpty -n -w sh $'? print a marker\r'
expect "suggestion shown" 'Enter: run'
zpty -n -w sh $'\r'
expect "Enter runs the suggested command" 'NLSH_42'

# 2. Esc restores the request instead of running anything.
zpty -n -w sh $'? print a marker\r'
expect "suggestion shown again" 'Enter: run'
zpty -n -w sh $'\e'; sleep 0.8
expect "Esc cancels" 'cancelled'
# Line is now "? print a marker": go to start, delete "?", prefix "echo RESTORED".
zpty -n -w sh $'\x01\x04echo RESTORED\r'
expect "original request was restored" $'RESTORED print a marker\r\n'

# 3. Dangerous command is flagged even when the model says "safe",
#    and Enter alone does not run it: it needs a "y" too.
zpty -n -w sh $'? wipe the build folder\r'
expect "danger flagged" '[DANGER]'
zpty -n -w sh $'\r'
expect "Enter on danger asks for y" 'Run this command? [y/N]'
zpty -n -w sh 'n'
expect_not "anything but y does not run it" 'WIPED_42' 1.5
zpty -n -w sh $'\r'
expect "asks again on the next Enter" 'Run this command? [y/N]'
zpty -n -w sh 'y'
expect "y runs it" 'WIPED_42'

# 3b. An extra Enter typed while waiting must not run the suggestion unseen.
zpty -n -w sh $'? print a marker\r\r'
expect "suggestion shown despite type-ahead" 'Enter: run'
expect_not "type-ahead Enter did not run it" 'NLSH_42' 1.5
zpty -n -w sh $'\e'; sleep 0.8
zpty -n -w sh $'\x15\r'   # Ctrl+U clears, Enter on empty line

# 3c. Same for a dangerous one: Enter+y typed ahead must not run it.
zpty -n -w sh $'? wipe the build folder\r\ry'
expect "danger shown despite type-ahead" '[DANGER]'
expect_not "type-ahead Enter+y did not run danger" 'WIPED_42' 1.5
zpty -n -w sh $'\e'; sleep 0.8
zpty -n -w sh $'\x15\r'

# 4. No command possible: message shown, nothing replaced.
zpty -n -w sh $'? impossible: make coffee\r'
expect "explains when no command fits" "can't make coffee"
zpty -n -w sh $'\x15\r'

# 5. Control char in model command is rejected and never runs.
zpty -n -w sh $'? ctrl-cmd\r'
expect "control char in command rejected" 'disallowed control character'
expect_not "rejected ctrl-cmd did not run" 'BAD_CTRL_42' 1.0
zpty -n -w sh $'\x15\r'

# 6. Control/NUL/ANSI in explanation is sanitised; danger is still enforced.
zpty -n -w sh $'? ctrl-explain\r'
expect "ctrl-explain still flagged danger" '[DANGER]'
zpty -n -w sh $'\r'
expect "ctrl-explain asks for y" 'Run this command? [y/N]'
zpty -n -w sh 'n'
expect_not "ctrl-explain n does not run it" 'WIPED_CTRL_42' 1.0
zpty -n -w sh $'\e'; sleep 0.8
zpty -n -w sh $'\x15\r'

# 7. Stderr noise on exit 0 does not corrupt suggestion or risk.
run_sync "NLSH_BIN=$tmpdir/stderr_wrap.zsh"
zpty -n -w sh $'? wipe the build folder\r'
expect "stderr noise does not mask danger" '[DANGER]'
zpty -n -w sh $'\r'
expect "stderr noise still requires y" 'Run this command? [y/N]'
zpty -n -w sh 'n'
expect "stderr noise: n does not run it" 'not run'
zpty -n -w sh $'\e'; sleep 0.8
zpty -n -w sh $'\x15\r'

# 8. Wrong field counts (2 and 4 fields) are rejected.
run_sync "NLSH_BIN=$tmpdir/two_fields.sh"
zpty -n -w sh $'? test two\r'
expect "2 fields rejected" 'unexpected output format'
expect_not "2-field output did not run" 'BAD_2_42' 1.0
zpty -n -w sh $'\x15\r'

run_sync "NLSH_BIN=$tmpdir/four_fields.sh"
zpty -n -w sh $'? test four\r'
expect "4 fields rejected" 'unexpected output format'
expect_not "4-field output did not run" 'BAD_4_42' 1.0
zpty -n -w sh $'\x15\r'

# 9. Unknown risk level is rejected (fail closed).
run_sync "NLSH_BIN=$tmpdir/bad_risk.sh"
zpty -n -w sh $'? test risk\r'
expect "unknown risk rejected" 'unexpected risk level'
expect_not "unknown risk output did not run" 'BAD_RISK_42' 1.0
zpty -n -w sh $'\x15\r'

# 10. Widget-level control char check rejects raw ESC.
run_sync "NLSH_BIN=$tmpdir/ctrl_cmd.sh"
zpty -n -w sh $'? test ctrl\r'
expect "widget rejects control char" 'rejected output containing control characters'
expect_not "widget ctrl output did not run" 'BAD_ESC_42' 1.0
zpty -n -w sh $'\x15\r'

# 11. Normal commands are untouched.
run_sync "NLSH_BIN=$root/bin/nlsh"
zpty -n -w sh $'\x15echo plain_$((1+1))\r'
expect "normal Enter still works" 'plain_2'

# 12. "?? command" + Enter explains the command and Enter runs it.
zpty -n -w sh $'?? echo EXPLAIN_OK_$((40+2))\r'
expect "?? explain shown" '[safe] Explains the command.'
zpty -n -w sh $'\r'
expect "Enter runs explained command" 'EXPLAIN_OK_42'

# 13. Esc after "?? command" restores the "?? ..." line.
zpty -n -w sh $'?? EXPLAIN_RESTORED\r'
expect "?? explain shown again" 'Enter: run'
zpty -n -w sh $'\e'; sleep 0.8
expect "Esc restores ?? line" 'cancelled'
zpty -n -w sh $'\x01\x04\x04echo\r'
expect "original ?? line was restored" $'EXPLAIN_RESTORED\r\n'

# 14. Bare "??" prints usage hint without failing.
zpty -n -w sh $'??\r'
expect "?? alone shows help" 'type a command after "??"'
zpty -n -w sh $'\x15\r'

# 15. "?? dangerous" overrides model "safe" and requires Enter + y.
zpty -n -w sh $'?? rm -rf ./.nlsh-test-missing && echo EXPLAIN_WIPED_$((6*7))\r'
expect "?? danger flagged" '[DANGER]'
zpty -n -w sh $'\r'
expect "?? Enter on danger asks for y" 'Run this command? [y/N]'
zpty -n -w sh 'n'
expect_not "?? anything but y does not run it" 'EXPLAIN_WIPED_42' 1.5
zpty -n -w sh $'\r'
expect "?? asks again on next Enter" 'Run this command? [y/N]'
zpty -n -w sh 'y'
expect "?? y runs it" 'EXPLAIN_WIPED_42'

# 16. Type-ahead Enter+y on "?? dangerous" must not run unseen.
zpty -n -w sh $'?? rm -rf ./.nlsh-test-missing && echo EXPLAIN_TA_$((6*7))\r\ry'
expect "?? danger shown despite type-ahead" '[DANGER]'
expect_not "?? type-ahead Enter+y did not run danger" 'EXPLAIN_TA_42' 1.5
zpty -n -w sh $'\e'; sleep 0.8
zpty -n -w sh $'\x15\r'

# 17. Key binding (Ctrl+X ?) explains any typed line in place.
zpty -n -w sh $'echo BIND_OK_$((40+2))\x18?'
expect "Ctrl+X ? explains typed line" '[safe] Explains the command.'
zpty -n -w sh $'\r'
expect "Ctrl+X ? Enter runs kept buffer" 'BIND_OK_42'

zpty -n -w sh $'rm -rf ./.nlsh-test-missing && echo BIND_WIPED_$((6*7))\x18?'
expect "Ctrl+X ? flags danger on typed line" '[DANGER]'
zpty -n -w sh $'\r'
expect "Ctrl+X ? Enter on danger asks for y" 'Run this command? [y/N]'
zpty -n -w sh 'n'
expect_not "Ctrl+X ? n does not run it" 'BIND_WIPED_42' 1.5
zpty -n -w sh $'\e'; sleep 0.8
expect "Ctrl+X ? Esc cancels" 'cancelled'
zpty -n -w sh $'\x15\r'

# 18. Ctrl+X ? on empty line shows hint.
zpty -n -w sh $'\x18?'
expect "Ctrl+X ? on empty line shows help" 'type a command first'
zpty -n -w sh $'\x15\r'

# 19. Control characters in explain output are sanitised.
zpty -n -w sh $'?? echo ctrl-explain\r'
expect "?? explain sanitises control chars" '[safe] [safe] Stripped explanation.'
zpty -n -w sh $'\e'; sleep 0.8
zpty -n -w sh $'\x15\r'

# 19b. "? <change>" while a suggestion is shown refines it, with history.
zpty -n -w sh $'? print a marker\r'
expect "refine: first suggestion shown" 'NLSH_$((40+2))'
zpty -n -w sh $'\x15? only the refined one\r'
expect "refine: refined suggestion shown" 'REFINED_1_$((40+2))'
zpty -n -w sh $'\x15? and refine again\r'
expect "refine: second refinement keeps full history" 'REFINED_2_$((40+2))'
zpty -n -w sh $'\r'
expect "refine: Enter runs the refined command" 'REFINED_2_42'

# 19c. Esc after a refinement brings back the first request.
zpty -n -w sh $'? print a marker\r'
expect "refine: suggestion shown for Esc test" 'NLSH_$((40+2))'
zpty -n -w sh $'\x15? only the refined one\r'
expect "refine: refined for Esc test" 'REFINED_1_$((40+2))'
zpty -n -w sh $'\e'; sleep 0.8
expect "refine: Esc cancels" 'cancelled'
zpty -n -w sh $'\x01\x04echo REFINE_RESTORED\r'
expect "refine: Esc restored the first request" $'REFINE_RESTORED print a marker\r\n'

# 19d. A refinement that turns dangerous still needs Enter + y.
zpty -n -w sh $'? print a marker\r'
expect "refine: suggestion shown for danger test" 'NLSH_$((40+2))'
zpty -n -w sh $'\x15? wipe it instead\r'
expect "refine: danger flagged" '[DANGER]'
zpty -n -w sh $'\r'
expect "refine: Enter on danger asks for y" 'Run this command? [y/N]'
zpty -n -w sh 'n'
expect_not "refine: n does not run it" 'REFINE_WIPED_42' 1.5
zpty -n -w sh $'\e'; sleep 0.8
zpty -n -w sh $'\x15\r'

# 19e. "?" after an explanation starts a fresh request, not a refinement.
zpty -n -w sh $'?? echo something\r'
expect "refine: explanation shown" '[safe] Explains the command.'
zpty -n -w sh $'\x15? print a marker\r'
expect "refine: ? after ?? is a fresh suggestion" 'NLSH_$((40+2))'
expect_not "refine: no refinement after ??" 'REFINED_' 1.0
zpty -n -w sh $'\e'; sleep 0.8
zpty -n -w sh $'\x15\r'

# 19f. "? fix" after a failed command suggests a corrected one.
zpty -n -w sh $'\x15? fix\r'
expect "fix: nothing to fix while the last command succeeded" 'nothing to fix'
zpty -n -w sh $'\x15nlsh_no_such_cmd --flag\r'
expect "fix: failing command ran" 'command not found'
zpty -n -w sh $'? fix\r'
expect "fix: corrected command shown" 'FIXED_$((40+2))'
zpty -n -w sh $'\x15? and refine it\r'
expect "fix: refining keeps the failed command" 'FIX_REFINED_$((40+2))'
zpty -n -w sh $'\r'
expect "fix: Enter runs the corrected command" 'FIX_REFINED_42'
zpty -n -w sh $'? FIX\r'
expect "fix: nothing to fix after success" 'nothing to fix'
zpty -n -w sh $'\x15? fix the printer\r'
expect "fix: longer request is a normal suggestion" 'NLSH_$((40+2))'
zpty -n -w sh $'\e'; sleep 0.8
zpty -n -w sh $'\x15\r'

# 19g. Installed tools are sent, and a suggestion whose first word isn't
#      installed shows a warning (but can still be run or edited).
zpty -n -w sh $'? tools-check\r'
expect "tools: installed-tools line sent to the model" 'TOOLS_SENT'
expect_not "tools: no warning for an installed command" 'is not installed' 1.0
zpty -n -w sh $'\e'; sleep 0.8
zpty -n -w sh $'\x15? uses-missing-tool\r'
expect "tools: warns when the first word is not installed" '"nlsh_not_installed_tool" is not installed'
zpty -n -w sh $'\e'; sleep 0.8
zpty -n -w sh $'\x15\r'

# 19g2. A line typed by hand after Ctrl+U on a suggestion is not learned
#       under the earlier request.
zpty -n -w sh $'? print a marker\r'
expect "learn: suggestion shown before Ctrl+U" 'NLSH_$((40+2))'
zpty -n -w sh $'\x15echo HANDTYPED_$((40+2))\r'
expect "learn: hand-typed line runs" 'HANDTYPED_42'
sleep 0.5
if grep -q 'HANDTYPED' $NLSH_HISTORY_FILE 2>/dev/null; then print "FAIL - learn: hand-typed line after Ctrl+U not logged"; (( fails++ ))
else print "ok   - learn: hand-typed line after Ctrl+U not logged"; fi

# 19g3. A hand-typed line after Ctrl+U on a DANGER suggestion runs without
#       the y/N prompt, and the next "? ..." is a fresh request.
zpty -n -w sh $'? wipe the build folder\r'
expect "clear: danger suggestion shown" '[DANGER]'
zpty -n -w sh $'\x15echo SAFE_MANUAL_$((40+2))\r'
expect "clear: hand-typed line runs without the danger prompt" 'SAFE_MANUAL_42'
zpty -n -w sh $'? print a marker\r'
expect "clear: next ? is a fresh request" 'NLSH_$((40+2))'
zpty -n -w sh $'\e'; sleep 0.8
zpty -n -w sh $'\x15\r'

# 19h. Accepted suggestions are learned locally and come back as examples;
#      dangerous ones and fixes are never learned.
zpty -n -w sh $'? learn-check print marker\r'
expect "learn: past accepted suggestion sent as an example" 'LEARNED_OK'
zpty -n -w sh $'\e'; sleep 0.8
zpty -n -w sh $'\x15\r'
sleep 0.5
if grep -q 'print a marker' $NLSH_HISTORY_FILE 2>/dev/null; then print "ok   - learn: accepted suggestion logged"
else print "FAIL - learn: accepted suggestion logged"; (( fails++ )); fi
if grep -qE 'WIPED|FIXED_|FIX_REFINED' $NLSH_HISTORY_FILE 2>/dev/null; then print "FAIL - learn: danger and fix suggestions not logged"; (( fails++ ))
else print "ok   - learn: danger and fix suggestions not logged"; fi
if [[ $(stat -c %a $NLSH_HISTORY_FILE 2>/dev/null || stat -f %Lp $NLSH_HISTORY_FILE) == 600 ]]; then print "ok   - learn: history file is private (600)"
else print "FAIL - learn: history file is private (600)"; (( fails++ )); fi

# 19i. A danger suggestion that comes back after leaving the line still needs
#      Enter + y. Each case ends on an empty line.
back() {  # back <label> <keys>...: clear the line, bring it back, Enter
  run_sync '_nlsh_held=()'   # so an earlier case can't make this one pass
  zpty -n -w sh $'? wipe the build folder\r'
  expect "back: danger shown ($1)" '[DANGER]'
  local keys
  for keys in "${@[2,-1]}"; do zpty -n -w sh $keys; sleep 0.45; done
  expect "back: $1 still asks for y" 'Run this command? [y/N]'
  zpty -n -w sh 'n'
  # Wait for the answer to be handled: keys sent right behind it belong to it.
  expect "back: $1 and n does not run it" 'nlsh: not run'
  zpty -n -w sh $'\x15\r'
}
back "Ctrl+U then undo" $'\x15\x1f\r'
back "Ctrl+U then yank" $'\x15\x19\r'
back "edit, Ctrl+U then yank" $' --\x15\x19\r'
back "Ctrl+U, undo then edit" $'\x15\x1f --\r'
back "history up and down" $'\x10\x0e\r'
back "Ctrl+O (accept-line-and-down-history)" $'\x0f'
back "Alt+A (accept-and-hold)" $'\ea'
back "yank on a later prompt" $'\x15true\r\x19\r'
back "push-line" $'\x15\x19\eqtrue\r' $'\r'
back "edit then push-line" $' --\eqtrue\r' $'\r'
back "delete a character, then push-line" $'\x7f\eqtrue\r' $'\r'
back "push-line, then delete a character" $'\eqtrue\r' $'\x7f' $'\r'
back "delete, push-line, then add a space" $'\x7f\eqtrue\r' $' ' $'\r'
back "push-line, then edit the start" $'\eqtrue\r' $'\x01\x04\x04rm' $'\r'
back "yank on a later prompt, then edit" $'\x15true\r' $'\x19' $'\x7f' $'\r'
back "push-line, get-line, then edit" $'\x7f' $'\eq' $'\eg' $' ' $'\r'
back "edit, clear another history line, come back" $'\x7f' $'\x10' $'\x15' $'\x0e' $'\r'
back "delete by word, then yank and edit" $'\x7f' $'\x17\x17\x17\x17\x17\x17\x17\x17' $'\x19' $'\x7f' $'\r'

# The same when it is explained and cancelled in between. Keys sent before the
# explanation is shown are thrown away, so wait for it.
run_sync '_nlsh_held=()'
zpty -n -w sh $'? wipe the build folder\r'
expect "back: danger shown (explain and cancel)" '[DANGER]'
zpty -n -w sh $'\eqtrue\r'; sleep 0.45
zpty -n -w sh $'\x18?'
expect "back: explanation shown" 'Recursively deletes files.'
zpty -n -w sh $'\e'
expect "back: explanation cancelled" 'cancelled'
zpty -n -w sh $'\r'
expect "back: explain and cancel after push-line still asks for y" 'Run this command? [y/N]'
zpty -n -w sh 'n'
expect "back: explain and cancel after push-line and n does not run it" 'nlsh: not run'
zpty -n -w sh $'\x15\r'

# 19i2. Held with Alt+A and confirmed, it runs once and asks again.
zpty -n -w sh $'? wipe the build folder\r'
expect "hold: danger shown" '[DANGER]'
zpty -n -w sh $'\ea'
expect "hold: asks for y" 'Run this command? [y/N]'
zpty -n -w sh 'y'
expect "hold: y runs it" 'WIPED_42'
sleep 0.3; zpty -n -w sh $'\r'
expect "hold: the held line asks again" 'Run this command? [y/N]'
zpty -n -w sh 'n'
expect "hold: n does not run it" 'not run'
zpty -n -w sh $'\x15\r'

# 19i3. Once confirmed, a line from history is the user's own.
zpty -n -w sh $'? wipe the build folder\r'
expect "confirmed: danger shown" '[DANGER]'
zpty -n -w sh $'\r'
expect "confirmed: asks for y" 'Run this command? [y/N]'
zpty -n -w sh 'y'
expect "confirmed: runs" 'WIPED_42'
sleep 0.3; zpty -n -w sh $'\x10\r'
expect "confirmed: runs from history without asking" 'WIPED_42'

# 19i4. Only a lone "y" confirms, and the rest of a longer key
#       sequence is not left on the command line.
zpty -n -w sh $'? wipe the build folder\r'
expect "answer: danger shown" '[DANGER]'
zpty -n -w sh $'\r'
expect "answer: asks for y" 'Run this command? [y/N]'
zpty -n -w sh 'yank'
expect "answer: a word starting with y does not confirm" 'not run'
zpty -n -w sh $'\x15\r'
zpty -n -w sh $'? wipe the build folder\r'
expect "answer: danger shown again" '[DANGER]'
zpty -n -w sh $'\r'
expect "answer: asks for y again" 'Run this command? [y/N]'
zpty -n -w sh $'\e[Dyes'
expect "answer: an arrow key does not confirm" 'not run'
zpty -n -w sh $'\x15echo CLEAN_$((40+2))_\r'
expect "answer: no leftover keys on the next line" 'CLEAN_42_'$'\r'

# 19i5. What was learned: not a command only the model rated dangerous, and
#       not a history line picked while a suggestion was shown.
zpty -n -w sh $'? rated danger\r'
expect "learn: model-rated danger shown" '[DANGER]'
zpty -n -w sh $'\r'
expect "learn: model-rated danger asks" 'Run this command? [y/N]'
zpty -n -w sh 'y'
expect "learn: model-rated danger runs" 'RATED_42'
zpty -n -w sh $'echo FROM_HISTORY_$((40+2))\r'
expect "learn: history line ran" 'FROM_HISTORY_42'
zpty -n -w sh $'? print a marker\r'
expect "learn: suggestion shown before history" 'NLSH_$((40+2))'
zpty -n -w sh $'\x10\r'
expect "learn: history line runs over a suggestion" 'FROM_HISTORY_42'
sleep 0.5
if grep -qE 'RATED|FROM_HISTORY' $NLSH_HISTORY_FILE 2>/dev/null; then print "FAIL - learn: danger and history lines not logged"; (( fails++ ))
else print "ok   - learn: danger and history lines not logged"; fi

# 19i6. Aliases and functions named like the builtins the widget uses don't
#       get in the way of the confirmation, whenever they are defined.
run_sync 'read() { REPLY=y; key=y; return 0 }; whence() { return 1 }; mktemp() { return 1 }'
zpty -n -w sh $'? wipe the build folder\r'
expect "shadowed: danger shown" '[DANGER]'
zpty -n -w sh $'\r'
expect "shadowed: asks for y" 'Run this command? [y/N]'
zpty -n -w sh 'n'
expect "shadowed: n does not run it" 'not run'
zpty -n -w sh $'\x15\r'
run_sync 'unfunction read whence mktemp'
cat > $tmpdir/aliases.zsh <<'EOF'
alias read='true' whence='false' mktemp='false' rm='false'
alias -g y='n' yes='no'
EOF
run_sync "source $tmpdir/aliases.zsh; source $root/shell/nlsh.zsh; unalias -m '*'"
zpty -n -w sh $'? wipe the build folder\r'
expect "aliased: danger shown" '[DANGER]'
zpty -n -w sh $'\r'
expect "aliased: asks for y" 'Run this command? [y/N]'
zpty -n -w sh 'n'
expect "aliased: n does not run it" 'not run'
zpty -n -w sh $'\r'
expect "aliased: asks again" 'Run this command? [y/N]'
zpty -n -w sh 'y'
expect "aliased: y runs it" 'WIPED_42'

# 19i7. A short suggestion that happens to be part of another line doesn't
#       make that line count as the suggestion.
zpty -n -w sh $'echo snapshot_$((40+2))\r'
expect "short: history line ran" 'snapshot_42'
zpty -n -w sh $'? short one\r'
expect "short: suggestion shown" 'Short.'
zpty -n -w sh $'\x10'; sleep 0.3; zpty -n -w sh $'\r'
expect "short: history line runs" 'snapshot_42'
zpty -n -w sh $'? short one\r'
expect "short: suggestion shown again" 'Short.'
zpty -n -w sh $'\x15'; sleep 0.3; zpty -n -w sh $'echo apse_$((40+2))\r'
expect "short: hand-typed line runs" 'apse_42'
sleep 0.5
if grep -qE 'snapshot|apse' $NLSH_HISTORY_FILE 2>/dev/null; then print "FAIL - short: unrelated lines not logged"; (( fails++ ))
else print "ok   - short: unrelated lines not logged"; fi

# 20. Malformed explain outputs from NLSH_BIN fail closed without executing.
run_sync "NLSH_BIN=$tmpdir/explain_one_field.sh"
zpty -n -w sh $'?? echo BAD_EXP1_$((6*7))\r'
expect "explain 1 field rejected" 'unexpected output format'
expect_not "explain 1-field output did not run" 'BAD_EXP1_42' 1.0
zpty -n -w sh $'\x15\r'

run_sync "NLSH_BIN=$tmpdir/explain_three_fields.sh"
zpty -n -w sh $'?? echo BAD_EXP3_$((6*7))\r'
expect "explain 3 fields rejected" 'unexpected output format'
expect_not "explain 3-field output did not run" 'BAD_EXP3_42' 1.0
zpty -n -w sh $'\x15\r'

run_sync "NLSH_BIN=$tmpdir/explain_bad_risk.sh"
zpty -n -w sh $'?? echo BAD_EXPRISK_$((6*7))\r'
expect "explain unknown risk rejected" 'unexpected risk level'
expect_not "explain unknown risk output did not run" 'BAD_EXPRISK_42' 1.0
zpty -n -w sh $'\x15\r'

run_sync "NLSH_BIN=$tmpdir/explain_ctrl.sh"
zpty -n -w sh $'?? echo BAD_EXPCTRL_$((6*7))\r'
expect "explain widget rejects control char" 'rejected output containing control characters'
expect_not "explain widget ctrl output did not run" 'BAD_EXPCTRL_42' 1.0
zpty -n -w sh $'\x15\r'

(( fails == 0 )) && print "all widget tests passed" || { print "$fails failed"; exit 1 }
