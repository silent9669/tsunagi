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
  echo '{"fetched":"2099-01-01T00:00:00Z","providers":['
  echo '{"id":"groq","name":"Groq","api":"https://api.groq.com/openai/v1","dialect":"openai-chat","models":["llama-3.3-70b-versatile","gpt-oss-120b"]},'
  echo '{"id":"cerebras","name":"Cerebras","api":"https://api.cerebras.ai/v1","dialect":"openai-chat","models":["llama3.1-8b"]},'
  echo '{"id":"openrouter","name":"OpenRouter","api":"https://openrouter.ai/api/v1","dialect":"openai-chat","models":["openrouter/free-code"]}'
  echo ']}'
} > "$HOME/Library/Caches/tsunagi/models.json"
# two keys already stored, so the picker shows ready rows: the e2e keychain
# ($TSUNAGI_E2E_DIR/keys.json) and the key index ($HOME/.config/tsunagi/keys.json).
# The catalogue supplies the endpoints, so the config only needs the index.
mkdir -p "$HOME/.config/tsunagi"
echo '{}' > "$HOME/.config/tsunagi/config.json"
echo '{"groq":"api.groq.com","cerebras":"api.cerebras.ai"}' > "$HOME/.config/tsunagi/keys.json"
echo '{"groq":"dummy","cerebras":"dummy"}' > "$E2E/keys.json"

SESS=""
cleanup() { for s in $SESS; do tmux kill-session -t "$s" 2>/dev/null || true; done; }
trap cleanup EXIT

ENVV="HOME='$HOME' TSUNAGI_E2E_DIR='$E2E' TSUNAGI_E2E_CLAUDE='$E2E/claude-stub' TSUNAGI_NO_ANIM=1"
cap() {
  tmux capture-pane -p -t "$1" | expand -t 8 | sed -e 's/[[:space:]]*$//' > "$OUT/$2.txt"
  awk '{ lines[NR]=$0 } END { last=NR; while (last > 0 && lines[last] == "") last--; for (i = 1; i <= last; i++) print lines[i] }'     "$OUT/$2.txt" > "$OUT/$2.tmp" && mv "$OUT/$2.tmp" "$OUT/$2.txt"
}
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
chk 01-picker "READY"
chk 01-picker "Groq"
chk 01-picker "Cerebras"
nope 01-picker "Claude (your subscription)"
nope 01-picker "groq/llama-3.3-70b-versatile"

text $S / 0.2
text $S groq 0.5
cap $S 02-search
chk 02-search "Groq"
nope 02-search "Cerebras"

key $S C-m 0.7
key $S C-m 0.8
cap $S 03-chain
chk 03-chain "primary"
chk 03-chain "+ Add fallback"

key $S a 0.4
cap $S 04b-chain-add
chk 04b-chain-add "Cerebras"
chk 04b-chain-add "Groq"
nope 04b-chain-add "groq/llama-3.3-70b-versatile"
text $S / 0.2
text $S cerebras 0.4
cap $S 04c-chain-add-search
nope 04c-chain-add-search "Groq"
key $S C-m 0.6
cap $S 04d-chain-add-models
chk 04d-chain-add-models "llama3.1-8b"
nope 04d-chain-add-models "cerebras/llama3.1-8b"
key $S C-m 0.6
cap $S 04-chain-two
chk 04-chain-two "fallback"
chk 04-chain-two "cerebras/llama3.1-8b"

text $S j 0.2
text $S K 0.3
cap $S 06-chain-reorder
chk 06-chain-reorder "1  cerebras/llama3.1-8b"
text $S J 0.3

key $S C-m 2.0
sleep 1
tmux capture-pane -p -J -S -100 -t $S > "$OUT/05-after-start.txt"
tmux kill-session -t $S 2>/dev/null || true
chk 05-after-start "STUB-CLAUDE-OK"
chk 05-after-start "STUB-MODEL groq/auto"
chk 05-after-start "starting on groq/auto"
nope 05-after-start "\[!!\] starting on"

# the chain is saved as a combo, and the launch model points at it
grep -q '"groq/auto"' "$HOME/.config/tsunagi/config.json" \
  || { echo "chain was not saved as a combo"; ok=0; }
grep -q '"model": "groq/auto"' "$HOME/.config/tsunagi/config.json" \
  || { echo "launch model was not saved"; ok=0; }

# --- session 2: provider-first search and model browsing ----------------------

M=tsunagi-e2e-add; SESS="$SESS $M"
tmux new-session -d -s $M -x 100 -y 30 "env $ENVV '$T'"
sleep 1.5
cap $M 09-home
chk 09-home "SAVED SETUP"
chk 09-home "Groq · llama-3.3-70b-versatile"
chk 09-home "Cerebras · llama3.1-8b"
chk 09-home "Start Claude Code"
text $M G 0.3
key $M C-m 0.6
cap $M 10-picker-all
chk 10-picker-all "READY"
chk 10-picker-all "Groq"
nope 10-picker-all "Claude (your subscription)"
text $M / 0.2
text $M cerebras 0.6
cap $M 11-search-cerebras
chk 11-search-cerebras "Cerebras"
nope 11-search-cerebras "Groq"
key $M C-m 0.6
cap $M 12-cerebras-models
chk 12-cerebras-models "llama3.1-8b"
chk 12-cerebras-models "+ Add another key"
nope 12-cerebras-models "cerebras/llama3.1-8b"
key $M Escape 0.4
tmux kill-session -t $M 2>/dev/null || true

# --- session 2b: the dashboard starts the saved chain with one enter ---------

H=tsunagi-e2e-home; SESS="$SESS $H"
tmux new-session -d -s $H -x 100 -y 30 "env $ENVV sh -c '\"$T\"; exec sh'"
sleep 1.5
key $H C-m 2.0
sleep 1
tmux capture-pane -p -J -S -100 -t $H > "$OUT/09b-home-start.txt"
tmux kill-session -t $H 2>/dev/null || true
chk 09b-home-start "STUB-CLAUDE-OK"
chk 09b-home-start "STUB-MODEL groq/auto"

# the picker flows below start from an empty launch model again
echo '{}' > "$HOME/.config/tsunagi/config.json"

# --- session 3: provider browser -> masked key form --------------------------

K=tsunagi-e2e-key; SESS="$SESS $K"
tmux new-session -d -s $K -x 100 -y 30 "env $ENVV '$T'"
sleep 1.2
text $K / 0.2
text $K openrouter 0.5
cap $K 20-provider-browser
chk 20-provider-browser "Providers"
chk 20-provider-browser "OpenRouter"
key $K C-m 0.5
cap $K 21-key-form
chk 21-key-form "Paste the OpenRouter key"
text $K sk-or-v1-e2e 0.4
cap $K 22-key-masked
nope 22-key-masked "sk-or-v1-e2e"
key $K C-m 0.7
cap $K 23-after-key
chk 23-after-key "openrouter/free-code"
grep -q '"openrouter":"sk-or-v1-e2e"' "$E2E/keys.json" \
  || { echo "openrouter key was not stored"; ok=0; }
tmux kill-session -t $K 2>/dev/null || true

# --- session 4: vim motions --------------------------------------------------

V=tsunagi-e2e-vim; SESS="$SESS $V"
tmux new-session -d -s $V -x 100 -y 30 "env $ENVV '$T'"
sleep 1.2
text $V j 0.3
cap $V 30-vim-j
chk 30-vim-j "❯   Groq"
text $V k 0.3
cap $V 31-vim-k
chk 31-vim-k "❯   Cerebras"
text $V G 0.3
cap $V 32-vim-bottom
nope 32-vim-bottom "❯   Cerebras"
text $V g 0.1
text $V g 0.3
cap $V 33-vim-top
chk 33-vim-top "❯   Cerebras"
key $V C-d 0.3
cap $V 34-vim-paged
nope 34-vim-paged "❯   Cerebras"
key $V C-u 0.3
cap $V 35-vim-pageback
chk 35-vim-pageback "❯   Cerebras"
text $V l 0.5
cap $V 36-vim-open
chk 36-vim-open "llama3.1-8b"
text $V h 0.5
cap $V 37-vim-back
chk 37-vim-back "Cerebras"
tmux kill-session -t $V 2>/dev/null || true

# --- real-size captures ------------------------------------------------------

for sz in "120 42" "100 30" "80 24" "60 20" "40 12" "30 8"; do
  set -- $sz; w=$1; h=$2
  s="tsunagi-e2e-cap$w"; SESS="$SESS $s"
  tmux new-session -d -s "$s" -x "$w" -y "$h" "env $ENVV '$T'"
  sleep 1.2
  cap "$s" "picker-${w}x${h}"
  text "$s" / 0.2
  text "$s" groq 0.4
  cap "$s" "picker-groq-${w}x${h}"
  key "$s" C-m 0.5
  key "$s" C-m 0.5
  cap "$s" "chain-${w}x${h}"
  tmux kill-session -t "$s" 2>/dev/null || true
done

chk "picker-120x42" "READY"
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
