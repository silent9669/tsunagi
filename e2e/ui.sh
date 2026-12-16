#!/bin/sh
# UI end to end: the picker, the chain and the launch card in real tmux panes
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
EOF
chmod +x "$E2E/claude-stub"
export TSUNAGI_E2E_CLAUDE="$E2E/claude-stub"

# a small cached catalogue so the picker has real provider models to list
mkdir -p "$HOME/Library/Caches/tsunagi"
{
  echo '{"providers":['
  echo '{"id":"groq","name":"Groq","api":"https://api.groq.com/openai/v1","dialect":"openai-chat","models":["llama-3.3-70b-versatile","gpt-oss-120b"]},'
  echo '{"id":"cerebras","name":"Cerebras","api":"https://api.cerebras.ai/v1","dialect":"openai-chat","models":["llama3.1-8b"]}'
  echo ']}'
} > "$HOME/Library/Caches/tsunagi/models.json"
# two keys already stored, so the picker shows ready rows: the e2e keychain
# ($TSUNAGI_E2E_DIR/keys.json) and the key index ($HOME/.config/tsunagi/keys.json).
# The catalogue supplies the endpoints, so the config only needs the index.
mkdir -p "$HOME/.config/tsunagi"
echo '{}' > "$HOME/.config/tsunagi/config.json"
echo '{"groq":"","cerebras":""}' > "$HOME/.config/tsunagi/keys.json"
echo '{"groq":"dummy","cerebras":"dummy"}' > "$E2E/keys.json"

SESS=""
cleanup() { for s in $SESS; do tmux kill-session -t "$s" 2>/dev/null || true; done; }
trap cleanup EXIT

ENVV="HOME='$HOME' TSUNAGI_E2E_DIR='$E2E' TSUNAGI_E2E_CLAUDE='$E2E/claude-stub' TSUNAGI_NO_ANIM=1"
cap() { tmux capture-pane -p -t "$1" | expand -t 8 > "$OUT/$2.txt"; }
key() { tmux send-keys -t "$1" "$2"; sleep "${3:-0.4}"; }
text() { tmux send-keys -l -t "$1" "$2"; sleep "${3:-0.4}"; }
ok=1
chk() { grep -q "$2" "$OUT/$1.txt" || { echo "MISSING in $1: $2"; ok=0; }; }
nope() { grep -q "$2" "$OUT/$1.txt" && { echo "LEAKED in $1: $2"; ok=0; } || true; }

# --- session 1: picker -> chain -> card -> launch ----------------------------

S=tsunagi-e2e; SESS="$S"
tmux new-session -d -s $S -x 100 -y 30 \
  "env $ENVV sh -c 'stty -a > \"$OUT/stty-before.txt\"; \"$T\"; echo APP-EXIT=\$?; stty -a > \"$OUT/stty-after.txt\"; exec sh'"
sleep 1.5
cap $S 01-picker
chk 01-picker "YOUR MODELS"
chk 01-picker "ADD A PROVIDER"
chk 01-picker "groq/llama-3.3-70b-versatile"
chk 01-picker "ready"

text $S groq 0.5
cap $S 02-search
chk 02-search "groq/llama-3.3-70b-versatile"
nope 02-search "cerebras/llama3.1-8b"

key $S C-m 0.8
cap $S 03-chain
chk 03-chain "primary"
chk 03-chain "+ add a target"

key $S a 0.4
text $S cerebras 0.4
key $S C-m 0.6
cap $S 04-chain-two
chk 04-chain-two "fallback 2"

key $S C-m 2.0
sleep 1
tmux capture-pane -p -J -S -100 -t $S > "$OUT/05-after-start.txt"
tmux kill-session -t $S 2>/dev/null || true
chk 05-after-start "STUB-CLAUDE-OK"
chk 05-after-start "STUB-MODEL groq/auto"

# the chain is saved as a combo, and the launch model points at it
grep -q '"groq/auto"' "$HOME/.config/tsunagi/config.json" \
  || { echo "chain was not saved as a combo"; ok=0; }
grep -q '"model": "groq/auto"' "$HOME/.config/tsunagi/config.json" \
  || { echo "launch model was not saved"; ok=0; }

# --- session 2: the add-a-provider section -----------------------------------

M=tsunagi-e2e-add; SESS="$SESS $M"
tmux new-session -d -s $M -x 100 -y 30 "env $ENVV '$T'"
sleep 1.5
cap $M 10-picker-all
chk 10-picker-all "YOUR MODELS"
chk 10-picker-all "ADD A PROVIDER"
text $M cerebras 0.6
cap $M 11-search-cerebras
chk 11-search-cerebras "cerebras/llama3.1-8b"
nope 11-search-cerebras "groq/llama-3.3-70b-versatile"
key $M Escape 0.4
tmux kill-session -t $M 2>/dev/null || true

# --- real-size captures ------------------------------------------------------

for sz in "120 42" "100 30" "80 24" "60 20" "40 12" "30 8"; do
  set -- $sz; w=$1; h=$2
  s="tsunagi-e2e-cap$w"; SESS="$SESS $s"
  tmux new-session -d -s "$s" -x "$w" -y "$h" "env $ENVV '$T'"
  sleep 1.2
  cap "$s" "picker-${w}x${h}"
  text "$s" groq 0.4
  cap "$s" "picker-groq-${w}x${h}"
  key "$s" Escape 0.3
  key "$s" Home 0.3
  key "$s" C-m 0.5
  cap "$s" "chain-${w}x${h}"
  tmux kill-session -t "$s" 2>/dev/null || true
done

chk "picker-120x42" "YOUR MODELS"
chk "picker-80x24" "ready"
chk "chain-80x24" "primary"

# --- theme captures ----------------------------------------------------------

for th in colour mono; do
  s="tsunagi-e2e-$th"; SESS="$SESS $s"
  tmux new-session -d -s "$s" -x 100 -y 30 "env $ENVV '$T' --theme $th"
  sleep 1.2
  tmux capture-pane -p -e -t "$s" | expand -t 8 > "$OUT/picker-100x30-$th-ansi.txt"
  tmux kill-session -t "$s" 2>/dev/null || true
done

# --- ascii fallback ----------------------------------------------------------

s=tsunagi-e2e-ascii; SESS="$SESS $s"
tmux new-session -d -s "$s" -x 80 -y 20 "env $ENVV LANG=C LC_ALL=C '$T'"
sleep 1.2
cap "$s" picker-ascii
tmux kill-session -t "$s" 2>/dev/null || true
nope picker-ascii '❯'

# captures must not contain a literal tab (stty dumps legitimately do)
for f in "$OUT"/*.txt; do
  case "$f" in */stty-*) continue ;; esac
  grep -q "$(printf '\t')" "$f" && { echo "TAB in $(basename "$f")"; ok=0; } || true
done

# captures are committed: drop temp paths and the per-run router address/token
sed -i '' -E 's#/[^ ]*/claude-stub#<claude-stub>#; s#127\.0\.0\.1:[0-9]+/[0-9a-f]{32}#127.0.0.1:PORT/TOKEN#; s#127\.0\.0\.1:[0-9]+#127.0.0.1:PORT#g' "$OUT/05-after-start.txt" 2>/dev/null || true

# terminal state: stty before/after must match
diff "$OUT/stty-before.txt" "$OUT/stty-after.txt" >/dev/null \
  && echo "stty: identical" || { echo "stty DIFFERS"; ok=0; }

[ "$ok" = 1 ] && echo "e2e-ui: ok" || { echo "e2e-ui: FAILED"; exit 1; }
