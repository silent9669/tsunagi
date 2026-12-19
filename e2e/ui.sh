#!/bin/sh
# UI end to end: the tabbed workspace and the launch card in real tmux panes
# against the e2e build (file keychain, stub claude). Temp HOME only.
set -eu
cd "$(dirname "$0")/.."
export LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8
command -v tmux >/dev/null 2>&1 || { echo "tmux not found: brew install tmux"; exit 1; }
OUT=docs/ui/captures
mkdir -p "$OUT"
rm -f "$OUT"/*.txt

mkdir -p .build
T=.build/tsunagi-e2e
go build -tags e2e -o "$T" .

HOME=$(mktemp -d)
E2E=$(mktemp -d)
export HOME TSUNAGI_E2E_DIR="$E2E" TSUNAGI_NO_ANIM=1
cat > "$E2E/claude-stub" <<'EOF'
#!/bin/sh
echo "STUB-CLAUDE-OK $ANTHROPIC_BASE_URL"
echo "STUB-MODEL $ANTHROPIC_MODEL"
echo "STUB-PLUGIN $@"
EOF
chmod +x "$E2E/claude-stub"
export TSUNAGI_E2E_CLAUDE="$E2E/claude-stub"

# a small cached catalogue so the workspace has providers and models to show
mkdir -p "$HOME/Library/Caches/tsunagi"
{
  echo '{"fetched":"2099-01-01T00:00:00Z","providers":['
  echo '{"id":"groq","name":"Groq","api":"https://api.groq.com/openai/v1","dialect":"openai-chat","models":["llama-3.3-70b-versatile","gpt-oss-120b"],"caps":{"llama-3.3-70b-versatile":{"tools":true,"context":131072}}},'
  echo '{"id":"cerebras","name":"Cerebras","api":"https://api.cerebras.ai/v1","dialect":"openai-chat","models":["llama3.1-8b"]},'
  echo '{"id":"openrouter","name":"OpenRouter","api":"https://openrouter.ai/api/v1","dialect":"openai-chat","models":["openrouter/free-code"]}'
  echo ']}'
} > "$HOME/Library/Caches/tsunagi/models.json"
# two keys already stored, so the workspace shows ready providers
mkdir -p "$HOME/.config/tsunagi"
echo '{"ui":{"onboarded":true}}' > "$HOME/.config/tsunagi/config.json"
echo '{"groq":"api.groq.com","cerebras":"api.cerebras.ai"}' > "$HOME/.config/tsunagi/keys.json"
echo '{"groq":"dummy","cerebras":"dummy"}' > "$E2E/keys.json"

SESS=""
cleanup() { for s in $SESS; do tmux kill-session -t "$s" 2>/dev/null || true; done; }
trap cleanup EXIT

BASE="TSUNAGI_E2E_DIR='$E2E' TSUNAGI_E2E_CLAUDE='$E2E/claude-stub' TSUNAGI_NO_ANIM=1 TSUNAGI_NO_MOD=1"
ENVV="HOME='$HOME' $BASE"

# fresh_home makes a private HOME with the fixtures a session needs, so one
# session can never change what another sees.
fresh_home() {
  h=$(mktemp -d)
  mkdir -p "$h/.config/tsunagi" "$h/Library/Caches/tsunagi"
  cp "$HOME/Library/Caches/tsunagi/models.json" "$h/Library/Caches/tsunagi/models.json"
  echo '{"groq":"api.groq.com","cerebras":"api.cerebras.ai"}' > "$h/.config/tsunagi/keys.json"
  if [ -n "${1:-}" ]; then printf '%s\n' "$1" > "$h/.config/tsunagi/config.json"; else echo '{"ui":{"onboarded":true}}' > "$h/.config/tsunagi/config.json"; fi
  echo "$h"
}

cap() {
  tmux capture-pane -p -t "$1" | expand -t 8 | sed -e 's/[[:space:]]*$//' > "$OUT/$2.txt"
  awk '{ lines[NR]=$0 } END { last=NR; while (last > 0 && lines[last] == "") last--; for (i = 1; i <= last; i++) print lines[i] }'     "$OUT/$2.txt" > "$OUT/$2.tmp" && mv "$OUT/$2.tmp" "$OUT/$2.txt"
}
# Return is a key name, not C-m: the workspace reads Enter by its key code, and
# ctrl+m can arrive as a plain character.
key() {
  case "$2" in
    C-m|Enter|Return) tmux send-keys -t "$1" Enter ;;
    *) tmux send-keys -t "$1" "$2" ;;
  esac
  sleep "${3:-0.6}"
}
text() { tmux send-keys -l -t "$1" "$2"; sleep "${3:-0.6}"; }
# waitfor waits for a pattern on the pane instead of a fixed sleep, so a slow
# start waits and a fast one moves on. It returns 0 either way: the checks
# below say what should be on the screen.
waitfor() {
  i=0
  while [ "$i" -lt 60 ]; do
    tmux capture-pane -p -t "$1" 2>/dev/null | grep -q "$2" && return 0
    sleep 0.15
    i=$((i+1))
  done
  return 0
}
ok=1
chk() { grep -q "$2" "$OUT/$1.txt" || { echo "MISSING in $1: $2"; ok=0; }; }
nope() { grep -q "$2" "$OUT/$1.txt" && { echo "LEAKED in $1: $2"; ok=0; } || true; }

# --- session 1: plan -> reorder by grabbing -> start -------------------------

S=tsunagi-e2e; SESS="$S"
tmux new-session -d -s $S -x 120 -y 34 \
  "env $ENVV sh -c 'stty -a > \"$OUT/stty-before.txt\"; \"$T\"; echo APP-EXIT=\$?; stty -a > \"$OUT/stty-after.txt\"; exec sh'"
waitfor $S "Home"
cap $S 01-home
chk 01-home "Home"
chk 01-home "PLAN"
chk 01-home "Open Plan"
chk 01-home "⌂"
nope 01-home "Claude (your subscription)"

# the provider list lives one tab away
key $S 3 1.0
cap $S 02-providers
chk 02-providers "READY"
chk 02-providers "no key"

# / searches the provider list
key $S / 0.4
text $S groq 0.6
cap $S 02b-provider-search
chk 02b-provider-search "Groq"
nope 02b-provider-search "Cohere"
key $S Escape 0.5

# enter opens the highlighted provider: its keys, config and models
key $S C-m 1.5
cap $S 03-provider-detail
chk 03-provider-detail "KEYS"
chk 03-provider-detail "MODELS"
chk 03-provider-detail "Add another key"

# d asks first, then removes every key the provider holds
key $S d 0.6
cap $S 04-remove-confirm
chk 04-remove-confirm "Remove key for Groq?"
key $S y 0.8
cap $S 05-after-remove
chk 05-after-remove "No key stored."
key $S q 1.0

# --- session 2: a plan built by hand, reordered by grabbing ------------------

# what the plan screen itself writes for this chain: a combo named after the
# head provider, and that combo name as the launch model
PLANCFG='{"model":"groq/auto","combos":{"groq/auto":{"targets":["groq/llama-3.3-70b-versatile","cerebras/llama3.1-8b"],"strategy":"priority"}},"ui":{"anim":false,"onboarded":true}}'
echo "$PLANCFG" > "$HOME/.config/tsunagi/config.json"
P=tsunagi-e2e-plan; SESS="$SESS $P"
PH=$(fresh_home "$PLANCFG")
tmux new-session -d -s $P -x 120 -y 34 "env HOME='$PH' $BASE '$T'; echo APP-EXIT=\$?; sleep 20"
waitfor $P "Start Claude Code"
# a bare tsunagi opens on Home; the plan is one tab away
cap $P 09b-home-saved
chk 09b-home-saved "Start Claude Code"
key $P 2 0.8
cap $P 10-plan-saved
chk 10-plan-saved "primary"
chk 10-plan-saved "fallback 1"
nope 10-plan-saved "Start session"

key $P Down 1.0
cap $P 11-cursor-moved
chk 11-cursor-moved "❯  *2  *llama3.1-8b"
text $P " " 1.0
cap $P 12-grabbed
chk 12-grabbed "space drop"
key $P Up 1.0
cap $P 13-carried
chk 13-carried "moving"
chk 13-carried "cerebras"
text $P " " 1.0
cap $P 14-dropped
chk 14-dropped "edited"

# + Add target: pick a provider, then its model, and it joins the plan
key $P a 0.8
cap $P 16-add-provider
chk 16-add-provider "Add target"
chk 16-add-provider "Cerebras"
chk 16-add-provider "Groq"
text $P groq 0.6
key $P C-m 1.5
cap $P 17-add-models
chk 17-add-models "llama-3.3-70b-versatile"
chk 17-add-models "gpt-oss-120b"
text $P gpt-oss 0.6
key $P C-m 0.8
cap $P 18-plan-added
chk 18-plan-added "gpt-oss-120b"
chk 18-plan-added "fallback 2"

# enter on a plan row opens that provider's page to change the model there
key $P k 0.6
cap $P 18b-row-cursor
key $P C-m 1.5
cap $P 18c-change-model
chk 18c-change-model "Change model"
chk 18c-change-model "Groq"
# From a plan row there is no provider list to go back to: one escape
# closes the dialog and the plan is showing again.
key $P Escape 0.8
cap $P 18d-change-back
chk 18d-change-back "llama-3.3-70b-versatile"
nope 18d-change-back "Change model"
# start belongs to the dashboard: Home with the cursor on Start, one enter
key $P 1 0.8
cap $P 19-home-edited
chk 19-home-edited "Start Claude Code"
tmux send-keys -t $P Enter
started=0
for i in 1 2 3 4 5 6 7 8 9 10; do
  sleep 0.5
  tmux capture-pane -p -J -S -200 -t $P > "$OUT/15-after-start.txt" 2>/dev/null || continue
  if grep -q "STUB-CLAUDE-OK" "$OUT/15-after-start.txt"; then started=1; break; fi
done
[ "$started" = 1 ] || { echo "the plan session did not start"; ok=0; }
key $P q 1.0
tmux kill-session -t $P 2>/dev/null || true
chk 15-after-start "STUB-CLAUDE-OK"
chk 15-after-start "STUB-MODEL cerebras/auto"
chk 15-after-start "starting on cerebras/auto"
# the reordered plan with the added target was saved under cerebras/auto
python3 - "$PH/.config/tsunagi/config.json" <<'SAVECHK' || { echo "the plan was not saved: $(cat "$PH/.config/tsunagi/config.json")"; ok=0; }
import json,sys
c=json.load(open(sys.argv[1]))
t=c["combos"]["cerebras/auto"]["targets"]
ok = len(t)==3 and t[0].startswith("cerebras/") and "gpt-oss-120b" in t[2]
raise SystemExit(0 if ok else 1)
SAVECHK

# --- session 3: home -> start -------------------------------------------------

H=tsunagi-e2e-home; SESS="$SESS $H"
HH=$(fresh_home "$(cat "$PH/.config/tsunagi/config.json")")
tmux new-session -d -s $H -x 120 -y 34 "env HOME='$HH' $BASE sh -c '\"$T\"; exec sh'"
waitfor $H "Start Claude Code"
cap $H 20-home
chk 20-home "PLAN"
chk 20-home "Start Claude Code"
# the cursor starts on Start: one enter launches
tmux send-keys -t $H Enter
started=0
for i in 1 2 3 4 5 6 7 8 9 10; do
  sleep 0.5
  tmux capture-pane -p -J -S -200 -t $H > "$OUT/21-home-start.txt" 2>/dev/null || continue
  if grep -q "STUB-CLAUDE-OK" "$OUT/21-home-start.txt"; then started=1; break; fi
done
[ "$started" = 1 ] || { echo "the home session did not start"; ok=0; }
tmux kill-session -t $H 2>/dev/null || true
chk 21-home-start "STUB-CLAUDE-OK"

# --- session 4: providers -> a masked key form --------------------------------

K=tsunagi-e2e-key; SESS="$SESS $K"
KH=$(fresh_home '{"ui":{"anim":false,"onboarded":true}}')
tmux new-session -d -s $K -x 120 -y 34 "env HOME='$KH' $BASE '$T'"
waitfor $K "Home"
key $K 3 0.6
# search, then enter opens the provider's page
key $K / 0.4
text $K openrouter 0.6
cap $K 28-provider-search
chk 28-provider-search "OpenRouter"
nope 28-provider-search "Cerebras"
key $K C-m 1.5
cap $K 29-provider
chk 29-provider "OpenRouter"
chk 29-provider "MODELS"
# a opens the key dialog (one-column page: no focus step)
tmux send-keys -t $K "a"
for i in 1 2 3 4 5 6 7 8; do
  sleep 0.4
  tmux capture-pane -p -J -t $K | grep -q "Store a key" && break
done
cap $K 30-key-form
chk 30-key-form "Store a key"
text $K sk-or-v1-e2e-secret 0.4
cap $K 31-key-masked
nope 31-key-masked "sk-or-v1-e2e-secret"
tmux send-keys -t $K Escape
sleep 0.6
cap $K 32-provider-back
chk 32-provider-back "OpenRouter"
key $K Escape 0.8
cap $K 33-provider-list
chk 33-provider-list "READY\|Providers"
tmux kill-session -t $K 2>/dev/null || true

# --- session 5: the watch and status tabs render ------------------------------

W=tsunagi-e2e-tabs; SESS="$SESS $W"
WH=$(fresh_home)
tmux new-session -d -s $W -x 120 -y 34 "env HOME='$WH' $BASE '$T'"
waitfor $W "Home"
key $W 5 0.6
cap $W 41-status
chk 41-status "CHECKS"
chk 41-status "claude"
key $W 4 0.6
cap $W 42-usage
chk 42-usage "TRAFFIC"
key $W 6 0.8
cap $W 43-settings
chk 43-settings "Run setup again"
chk 43-settings "Check for updates"
chk 43-settings "theme  colour"
# the second action checks for updates; e2e never reaches the network
key $W j 0.3
key $W C-m 0.8
cap $W 44-update-check
chk 44-update-check "update check unavailable here"
# the first action reopens setup, escape cancels back to settings
key $W k 0.3
key $W C-m 0.8
cap $W 45-setup
chk 45-setup "Step 1 of 4"
chk 45-setup "Boot intro"
key $W Escape 0.6
cap $W 46-settings-back
chk 46-settings-back "Run setup again"
tmux kill-session -t $W 2>/dev/null || true

# --- session 6: removing a provider takes its targets out of the plan --------

R=tsunagi-e2e-remove; SESS="$SESS $R"
RH=$(fresh_home "$PLANCFG")
RE=$(mktemp -d)
echo '{"groq":"dummy","cerebras":"dummy"}' > "$RE/keys.json"
tmux new-session -d -s $R -x 120 -y 34 "env HOME='$RH' TSUNAGI_E2E_DIR='$RE' TSUNAGI_E2E_CLAUDE='$E2E/claude-stub' TSUNAGI_NO_ANIM=1 TSUNAGI_NO_MOD=1 '$T'"
waitfor $R "Home"
key $R 3 0.8
key $R / 0.4
text $R groq 0.6
key $R C-m 1.5
cap $R 50-groq-page
chk 50-groq-page "Groq"
key $R d 0.6
key $R y 0.8
cap $R 51-after-remove
chk 51-after-remove "No key stored."
key $R 2 0.8
cap $R 52-plan-after-remove
chk 52-plan-after-remove "llama3.1-8b"
nope 52-plan-after-remove "llama-3.3-70b-versatile"
key $R 1 0.6
cap $R 53-home-after-remove
nope 53-home-after-remove "llama-3.3-70b-versatile"
python3 - "$RH/.config/tsunagi/config.json" <<'REMCHK' || { echo "the plan still names the removed provider: $(cat "$RH/.config/tsunagi/config.json")"; ok=0; }
import json,sys
c=json.load(open(sys.argv[1]))
raise SystemExit(0 if c.get("model") == "cerebras/llama3.1-8b" else 1)
REMCHK
tmux kill-session -t $R 2>/dev/null || true

# --- real-size captures ------------------------------------------------------

for sz in "120 42" "100 30" "80 24" "60 20" "40 12" "30 8"; do
  set -- $sz; w=$1; h=$2
  s="tsunagi-e2e-cap$w"; SESS="$SESS $s"
  CH=$(fresh_home "$PLANCFG")
  tmux new-session -d -s "$s" -x "$w" -y "$h" "env HOME='$CH' $BASE '$T'"
  waitfor "$s" "Home"
  cap "$s" "plan-${w}x${h}"
  key "$s" 3 0.6
  cap "$s" "providers-${w}x${h}"
  tmux kill-session -t "$s" 2>/dev/null || true
done

chk "plan-120x42" "Start Claude Code"
chk "providers-120x42" "READY"

# --- theme captures ----------------------------------------------------------

for th in colour mono; do
  s="tsunagi-e2e-$th"; SESS="$SESS $s"
  tmux new-session -d -s "$s" -x 100 -y 30 "env $ENVV '$T' --theme $th"
  waitfor "$s" "Home"
  tmux capture-pane -p -e -t "$s" | expand -t 8 > "$OUT/plan-100x30-$th-ansi.txt"
  tmux kill-session -t "$s" 2>/dev/null || true
done

# --- ascii fallback ----------------------------------------------------------

s=tsunagi-e2e-ascii; SESS="$SESS $s"
AH=$(fresh_home "$PLANCFG")
tmux new-session -d -s "$s" -x 80 -y 20 "env HOME='$AH' $BASE LANG=C LC_ALL=C '$T'"
waitfor "$s" "Home"
cap "$s" plan-ascii
tmux kill-session -t "$s" 2>/dev/null || true
nope plan-ascii '(❯|›|⌂)'

for f in "$OUT"/*.txt; do
  case "$f" in */stty-*) continue ;; esac
  grep -q "$(printf '\t')" "$f" && { echo "TAB in $(basename "$f")"; ok=0; } || true
done

# captures are committed: drop temp paths and the per-run router address/token
sed -i '' -E 's#/[^ ]*/claude-stub#<claude-stub>#; s#127\.0\.0\.1:[0-9]+/[0-9a-f]{32}#127.0.0.1:PORT/TOKEN#; s#127\.0\.0\.1:[0-9]+#127.0.0.1:PORT#g' "$OUT/15-after-start.txt" "$OUT/21-home-start.txt" 2>/dev/null || true

diff "$OUT/stty-before.txt" "$OUT/stty-after.txt" >/dev/null \
  && echo "stty: identical" || { echo "stty DIFFERS"; ok=0; }

[ "$ok" = 1 ] && echo "e2e-ui: ok" || { echo "e2e-ui: FAILED"; exit 1; }
