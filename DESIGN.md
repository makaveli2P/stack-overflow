# Stack Overflow — design

One person runs `poker` on a computer. The other players connect with
`ssh -p 2222 <name>@<host-ip>`. Nobody else installs anything. The game is
No-Limit Texas Hold'em with play chips. One room, one table.

## Packages

| Package | Job | Depends on |
|---|---|---|
| `internal/cards` | Card, Deck (crypto/rand shuffle), hand evaluator | — |
| `internal/engine` | Pure NLHE table state machine. No goroutines, no clock, no I/O. Deterministic with a stacked deck. | cards |
| `internal/server` | Room: one goroutine owns the engine, the turn clock, the chip bank, sessions, chat. | engine |
| `internal/tui` | Bubble Tea model for one SSH session. Draws a `server.Snapshot`; sends `Session` calls. | server, engine, cards |
| `cmd/poker` | Flags, SSH server (charmbracelet/wish), host key, auth, wiring. | all |

The `api.go` files (and `cards/cards.go`, `cards/eval.go`) are the contracts.
Do not change exported signatures in them.

## Poker rules (engine)

- **Seats.** `Config.Seats` (2–10). A player who sits during a hand plays from the next hand.
- **Eligible for a hand:** seated, not sitting out, stack > 0. A hand needs 2 or more.
- **Button.** Before the first hand the button goes to the lowest eligible seat... then each hand it moves clockwise to the next eligible seat (simple moving button; no dead button).
- **Blinds (3+ players).** Small blind = next eligible seat after the button. Big blind = next eligible seat after the small blind. First to act preflop = next eligible seat after the big blind. Postflop, first to act = first live seat after the button.
- **Blinds (heads-up).** The button posts the small blind and acts first preflop. The other player posts the big blind and acts first on every later street.
- **Short blinds.** A player who cannot cover a blind posts all of the stack and is all-in. The amount to call preflop is still the full big blind. The minimum raise preflop is to 2 × big blind.
- **Bet sizes.** The minimum bet is the big blind (or all-in for less). A raise must raise by at least the size of the last full bet or raise on this street (first increment preflop = big blind). Maximum = all-in (no limit).
- **Incomplete all-in raise.** An all-in that raises by less than a full raise does not reopen the betting. A player who already acted and now faces only incomplete raises may call or fold, not raise. The min-raise increment does not change. Several incomplete raises that add up to a full raise do reopen the action (TDA rule).
- **Lone all-in.** When every other live player is all-in, a player may only call or fold (no bet or raise).
- **Round end.** A betting round ends when every player who is not all-in and not folded acted since the last full raise and matched the current bet. Preflop, the big blind gets the option to raise when the action is only calls.
- **Everyone folds.** The last player wins all pots. No cards are shown. Uncalled chips come back first.
- **Uncalled bet.** The part of the highest bet that nobody matched goes back to the bettor before the pots form (event `EvReturn`).
- **All-in run-out.** When at most one player can still bet, and all bets are matched, the engine deals the rest of the board at once and goes to showdown.
- **Side pots.** Build pots from each player's total `Committed`, level by level. Folded players' chips go into the pots, but folded players are not eligible. Each pot goes to the best hand among its eligible players.
- **Showdown.** Every live hand is shown (office game: no mucking). Order: last aggressor on the river first, else first live seat after the button.
- **Split pots.** Equal shares. The odd chips go one at a time to the winners in seat order, starting at the first seat after the button.
- **Busted.** After a hand, a player with stack 0 is `Busted` and is not dealt in until chips are added.
- **Stand / disconnect during a hand.** `Stand` folds a live hand at once, even out of turn. If that player was to act, play moves on. If one live player is left, that player wins.
- **Timeout.** `DefaultAction` = Check when legal, else Fold.
- **Chip conservation.** Sum of stacks + all bets + pots never changes within a hand, except through Sit/Stand/AddChips. Test this as an invariant.

### Event text (log lines)

Short, present tense, one line each. Examples:
`Hand #12 — Alice has the button`, `Bob posts small blind 10`, `Carol posts big blind 20`,
`Flop: K♠ 7♥ 2♦`, `Turn: K♠ 7♥ 2♦ [9♣]`, `Alice raises to 60`, `Bob calls 50`, `Carol folds`,
`Bob checks`, `Alice bets 120`, `Bob is all-in for 340`, `Uncalled 80 returned to Alice`,
`Bob shows A♠ K♦ — Pair of Kings`, `Bob wins 400 from the main pot with Pair of Kings`,
`Alice wins 120 from side pot 1`, `Carol is busted`.

## Server rules

- **Identity.** `key` = SSH public key fingerprint (`SHA256:...`) when the client offers a key, else `user:<ssh-username>`. Display name = SSH username, cut to 12 runes, printable only. If another online key uses the name, `Connect` returns `ErrNameInUse`.
- **Bank and leaderboard.** Each key has a ledger `{Name, Bank, BuyIns int, BoughtChips int64}`. `Sit` moves the whole bank to the table; when the bank is 0 the player buys in: `BoughtChips += StartingStack`, `BuyIns++`. `Rebuy` does the same for a busted, seated player. `Stand` moves the stack back to the bank. `Net = Bank + stack - BoughtChips`. The room saves the ledger to `StatePath` (atomic write: temp file + rename) after each hand and each seat change, and on shutdown (batch 7 hardening: a failed save goes to the host log, and `SaveErr` reports it). On restart, chips that were on the table are in the bank (save the stack into the bank view when saving).
- **Hand loop.** When no hand runs and `CanStartHand()`, the room waits `NextHandDelay` (show `NextHandAt`), then calls `StartHand`. Re-check before the start.
- **Turn clock.** When `TurnTimeout > 0`, the player to act has that long. Then the room applies `DefaultAction`. A disconnected player's turn acts at once.
- **Disconnect.** `Close` marks the seat disconnected. At hand end, a disconnected seated player stands up (chips to bank). A reconnect with the same key before that keeps the seat.
- **Snapshots.** Each session gets a personal snapshot (own hole cards only). Channel buffer 1, newest wins (drain then send, non-blocking). Send after every change, and each second while a clock or next-hand timer runs.
- **Chat.** Strip control characters and ANSI escapes. Max 200 runes. Keep the last 100 lines. Rate limit: 5 messages per 5 seconds per session.
- **Log.** Keep the last 200 engine event lines plus room lines ("Alice joined", "Bob left").
- **Concurrency.** Only the `Run` goroutine touches the engine, ledger and session map. Session methods send a command struct with a reply channel and wait (or return `ErrRoomClosed` when the room stopped). Must pass `go test -race`.

## TUI spec

Draw a `server.Snapshot` with lipgloss. Felt-green oval table feel, but text only.
Layout target: 100×30 and up; must stay usable at 80×24 (compact mode).

- **Table:** seats around the board. Each seat box: name, stack, street bet, last action, card backs `🂠`/`[##]` or face cards. Mark button `(D)`, `SB`, `BB`, the player to act (bright border), folded (dim), all-in, sitting out, busted, disconnected. The viewer's seat is at the bottom centre (rotate seat order so the viewer is at the bottom).
- **Cards:** draw as small boxes, e.g.
  ```
  ┌───┐
  │A♠ │
  └───┘
  ```
  Red for ♥ ♦, white/black for ♠ ♣. Compact mode: `A♠ K♥` inline.
- **Centre:** board cards, pot total and side pots, street name, hand number.
- **Action bar** (only on your turn): `[F]old  [C]heck/[C]all 40  [R]aise  [A]ll-in 980`. `R` (or `B` when bet) opens an amount input: type digits, or ←/→ step by one big blind, ↑/↓ step by pot fractions; presets `1` = ½ pot, `2` = ⅔ pot, `3` = pot, `4` = all-in (clamp to MinTo..MaxTo). Enter confirms, Esc cancels. Show the turn clock as a bar/countdown.
- **Not seated:** show `[S]it` and the spectator list. **Busted:** `[B]uy back in`. Seated: `[O] sit out / back in`, `[L]eave seat`.
- **Side panel / tabs:** chat (the first and default tab), log (last lines), players. `Tab` cycles the panel. `T` or `/` opens chat input; Enter sends; Esc cancels.
- **Hand result:** after a hand, highlight winners, show shown hands and the hand name for `NextHandDelay`.
- `?` toggles help. `Q` / `Ctrl+C` quits (ask to confirm when in a live hand).
- Show one-line error notices from Session calls (e.g. "it is not your turn") for 3 seconds.
- Never block the Bubble Tea update loop on a Session call: run each call in a `tea.Cmd`.

---

# Batch 2 (features 1–9)

The contracts above were extended for batch 2: `engine/api.go` (Config.FirstHand,
Result.Players/NoShowdown/CanRabbit/Rabbit/Revealed, PlayerSummary, Event.Street/Action,
EvRabbit, EvReveal, RabbitHunt, ShowCards, Rename, HandNumber), `server/api.go`
(errors, Config money/admins, Me fields, PlayerStats, Money, Balance, Transfer,
Settlement, Snapshot.Stats/Settle/Alert, ConnectWith, KnownKey, PINAccountExists,
CheckPIN, CreatePINAccount, SetName, LinkPIN, RabbitHunt, ShowCards, SetAlerts,
MarkSettled, ReadStats, MergeAccounts) and `tui/api.go` (Options, Alert, New).

## 1. Amount editor keys

Presets: `h` = ½ pot, `t` = ⅔ pot, `p` = pot, `a` = all-in. Digits `0`–`9` ALWAYS
type the amount (the first digit typed replaces the prefilled amount; later
digits append). Backspace deletes a digit. `←`/`→` = one big blind less/more,
`↑`/`↓` = next/previous pot-fraction step. Enter sends. Esc closes the editor.
`c` = check/call and `f` = fold work while the editor is open (they close it and
act). Remove every other hidden binding in the editor (no vim keys). Pot sizes
use the standard pot-raise formula: pot-size raise total = current bet + (pot
after calling). Clamp to MinTo..MaxTo; show "ALL-IN" when the amount equals MaxTo.

## 2. Your hand under your cards

When the viewer holds live cards and the board has 3+ cards, show the best hand
name directly under the viewer's hole cards (e.g. "Two Pair, Kings and Sevens"),
and mark the cards that make it (hole cards and board cards) with a highlight
(e.g. a bright/underlined edge). Preflop show "Pocket Kings" / "A♠ K♦ suited"
style hint is optional. Use `cards.Best`. Compact mode: show the name on the line
under the viewer's inline cards. Never show it for other players' hidden cards.

## 3. Stats dashboard

`D` opens a full-screen dashboard (Esc or `D` closes it). Two tabs, switched
with Tab or ←/→: **Stats** and **Settle up**.

Stats table columns (drop low-priority columns at narrow widths, in this order of
priority): Player, Net (period, chips and money), Hands, Won, VPIP %, PFR %,
WTSD % (showdowns / saw flop), W$SD % (showdowns won / showdowns), Biggest pot,
Best hand, All-ins, Buy-ins, Lifetime net. Mark online players (●) and the viewer.
Percentages show "—" when the denominator is 0. ↑/↓ moves a row cursor; Enter on
a row shows a detail card for that player (best hand with its 5 cards drawn,
all numbers with labels and one-line explanations of VPIP/PFR/WTSD/W$SD).

Stats come from `engine.Result.Players` at each hand end (server). Hands = dealt
in. HandsWon = Won > 0. BiggestPot = max Won in one hand. BestHand = max
`HandValue` shown at showdown (compare with `HandValue.Compare`), store value and
cards. Persist all stats in the state file.

`stack-overflow stats` (host CLI) prints the same table plus the settlement to
stdout (works while the server runs: it reads the file without the lock, read-only).

## 4. Settle up

Money: `ChipsPerUnit` chips = 1 currency unit (default 5, so a 1,000-chip buy-in
costs ₹200). Defaults: stack 1000, blinds 5/10, currency "₹", next-hand delay 20s.
The state file keeps the rate of the open period (batch 7 hardening, money-1).
Flags: `-chips-per-unit`, `-currency`, `-admin name1,name2` (batch 7: credentials, not names).

Period net = bank + chips on table (incl. chips in a live hand) − chips bought in
this period. Settle tab: balances (green = receives, red = pays), then the
transfers: "Bob pays Alice ₹350.00" (format money with the currency symbol and
Indian/plain thousands separators; drop ".00" when whole). Then history of past
periods. Admins see "[M] Mark everything settled" which asks to confirm (type
`yes`). Admin = connection from a loopback address (host machine) or a name
in `-admin` (batch 7: a credential in `-admin`). Only between hands; it stands everyone up, zeroes banks and period
counters, keeps lifetime stats and records the period in History.

Greedy transfers: repeatedly match the largest debtor with the largest
creditor, pay min(|debt|, credit). Money rounding: convert chips to hundredths
with round-half-away-from-zero, then give any ±1 remainder to the largest
balance so the money balances sum to exactly zero.

## 5. Rabbit hunt

Between hands, when `Result.CanRabbit`, any seated player can press `H`. The
engine deals the remaining board cards from the same deck (burn before each
street as in a real deal) into `Result.Rabbit`. The TUI draws them next to the
board, dimmed/dashed and labelled "rabbit". Log line: "Rabbit hunt (Bob): [9♣] [A♥]".
The deck of the last hand must therefore be kept until the next StartHand.

## 6. Winner shows

Between hands after a NoShowdown win, the winner sees "Show: [1] left  [2] right
[3] both". The engine adds the cards to `Result.Revealed`; all viewers see them
face up on the winner's seat with a "shown" mark; log "Alice shows A♠". A second
call can add the other card. Never possible after a showdown or for non-winners.

## 7. Alerts (bell + desktop notification)

Server sets `Snapshot.Alert` = "turn" in the first snapshot where the viewer must
act, and "hurry" once when ≤5s remain on the viewer's clock. Each cue appears in
exactly one snapshot for that session. The TUI, when `Me.Alerts` is on, calls
`Options.Alert`: on "turn": Bell + Notify("Your turn — <last action text, e.g.
Bob raises to 60>"); on "hurry": Bell + Notify("5 seconds left"). Notify only when
the terminal reported focus-out (Bubble Tea focus reporting: `tea.WithReportFocus`;
handle `tea.FocusMsg` / `tea.BlurMsg`; assume focused until the first BlurMsg). Bell always.
`N` toggles alerts (SetAlerts, saved per account) and shows a notice.
cmd writes BEL as "\a" and the notification as OSC 9: "\x1b]9;<title>: <body>\x07"
(strip control chars from the text), through a mutex-protected writer that also
wraps the program output (tea.WithOutput), so an alert is never written inside a frame.

## 8. Name: Stack Overflow

App name everywhere: "Stack Overflow" (title bar, welcome, help, README, host
startup banner, SSH connect errors). Binary `stack-overflow` built from
`cmd/stack-overflow`. State dir `~/.stack-overflow/` (`state.json`,
`host_ed25519`). The old files in `~/.office-poker/` come over with two rules
(see the batch 10 audit). The host key comes over when the new host key does not
exist, so colleagues get no host-key warning. The old bank comes over only one
time: when the new folder has no host key, no `state.json` and no marker file.
Then marker files in both folders stop a second copy. One line tells about each
copy. State file v2 migrates v1
ledgers (each v1 key becomes one account; "user:<name>" v1 identities become PIN
accounts WITHOUT a PIN: the first login with that name sets the PIN).

## 9. Player profiles

Identity: `key:<SHA256 fp>` for key logins; `pin:<login>` for keyboard-interactive
logins (login = lower-cased SSH user, trimmed, 1–32 runes). Accounts have an
internal id, a display name, any number of key fingerprints and at most one
PIN login (bcrypt hash, golang.org/x/crypto/bcrypt, cost 10).

SSH auth (cmd):
- Public key offered → accept (record the fingerprint in the ssh context
  permissions/extension as now). If `-password` is set, ALSO require the
  shared password via keyboard-interactive (as now).
- No key → keyboard-interactive: (if `-password`: ask the shared password
  first), then if `PINAccountExists(login)`: prompt `PIN for "<login>": ` (echo
  off) → CheckPIN; else prompt `New player "<login>". Choose a 4-digit PIN: ` and
  `Type the PIN again: ` → CreatePINAccount. Up to 3 tries per connection.
  Also allow the plain "password" auth method for the PIN (some clients prefer
  it) only when an account exists.
- Shared password: also read from env `STACK_OVERFLOW_PASSWORD` (flag wins) so it
  is not visible in `ps`.
- Limits: at most 64 concurrent SSH connections in total and 8 per remote IP;
  extra connections get a short message and close.
- Admin: remote address is loopback, or display name in `-admin` (batch 7:
  a credential in `-admin`).

Welcome screen (TUI) when `Me.NeedsName`: box titled STACK OVERFLOW, "Pick the
name others see", input prefilled with `Me.Name`, Enter saves (SetName), Esc keeps
the suggested name (SetName with it). When `Me.CanLink`, also "Played before with
a PIN? Press Tab (or Ctrl+L) to link" → a two-field form (login, PIN, masked) → LinkPIN.
When `Me.Keyless`, show the tip: "Make an SSH key and never type a PIN again:
ssh-keygen -t ed25519 (press Enter 3 times)".
`M` (my profile) opens a small box: rename (SetName), alerts on/off, and shows
the login type (key / PIN).

Names: 1–12 runes after trimming; letters, digits, space, `-`, `_`, `.`; unique
across ALL accounts (NFKC + case fold; use golang.org/x/text). Reject confusable
mixes simply by allowing only one script per name (Latin, digits and the
punctuation above are always fine).

`stack-overflow merge "<from>" "<to>"` merges two accounts (server must be
stopped; ErrLocked otherwise).

Hand numbers continue across restarts (state file keeps the counter; pass
Config.FirstHand to the engine).

---

# Batch 3: more stats

Contracts extended: `engine.Result.Actions/Order/BigBlind/RunoutFrom` and
`engine.ActionRecord`; `cards.Equity`; `server.PlayerStats` fun fields and
`Host *HostStats`; `server.HostStats`; `ConnectOptions.Host`; `Me.Host`.
Stats count only hands from batch 3 onward (old hands have no action log).
State file: bump the version and migrate (new fields start at zero).

## Visibility

- **Fun stats** (everyone): bad beats, luckiest river, first win, nemesis.
- **Favourite hand**: only in the viewer's OWN row (`FavouriteHand` empty in
  every other row, for the host too). Never derive anything visible to others
  from hole cards that were not shown.
- **Host stats** (`PlayerStats.Host`): only when `Me.Host`. Host = connection from
  the server machine: loopback, or a remote IP equal to one of the machine's own
  interface addresses (cmd decides; re-read interfaces at each connect).
  A host is also an admin. `stack-overflow stats` prints everything (the file
  is the host's).

## Fun stat definitions

- **Bad beat**: a hand with a run-out (`RunoutFrom < 5`) where the player was
  live at the run-out with `cards.Equity` >= 0.70 for the MAIN pot (equity among
  the players eligible for the main pot, from the board at `RunoutFrom`) and
  won less than a full share of the main pot (lost it or split it). Count
  `BadBeats`; keep the highest equity in `WorstBeat` with the player's hole
  cards in `WorstBeatWith`. Use exact enumeration for <= 2 cards to come and
  20,000 samples otherwise.
- **Luckiest river**: a showdown hand where the main-pot winner (any winner if
  split) had a strictly worse best hand than some other main-pot contender on
  the turn (4-card board + hole cards) and won on the river. Amount = the
  player's Won in that hand. Keep the max in `LuckiestRiver` with `RiverCard`.
- **First win**: `FirstWinAfter` = the player's hand count (dealt in) at the
  first hand with Won > 0. Fixed once set.
- **Nemesis**: per hand, for each loser L (Won-Committed < 0) and winner W
  (> 0): flow(L→W) += |netL| × netW / (sum of positive nets), rounded to the
  nearest chip. Keep a pairwise matrix by account id (persist; MergeAccounts
  merges rows/columns; MarkSettled keeps it). Nemesis of X = the Y with the
  largest flow(X→Y) − flow(Y→X), when > 0.
- **Favourite hand**: count canonical starting hands ("AKs", "AKo", "77";
  higher rank first) for hands where the player had VPIP. Show the most
  frequent (tie: the stronger by rank order) with its count.

## Host stat definitions (all from `Result.Actions` and `Result.Order`)

Preflop, the big blind is not a raise (`RaisesBefore` counts bets/raises only).
- **3-Bet**: chance = the player acts preflop facing exactly one raise
  (`RaisesBefore == 1`) and did not make that raise; 3-bet = the action has
  `Raise`. Count each chance at most once per hand (the first such decision).
- **Fold to 3-Bet**: chance = the player made the first preflop raise and later
  faced a re-raise (their next preflop decision has `RaisesBefore >= 2`); fold =
  that decision is Fold.
- **Steal**: chance = the player's first preflop decision has `RaisesBefore == 0`,
  no player before them called (everyone before folded), and the player is the
  cutoff, the button or the small blind (positions from `Order`; cutoff = the
  seat before the button, only with 4+ players dealt in). Steal = that decision
  raised.
- **Limp**: chance = the player's first preflop decision has `RaisesBefore == 0`
  and the player is not the big blind; limp = that decision is Call.
- **C-Bet**: chance = the player made the last preflop raise, is live on the
  flop, and every flop decision before theirs was a Check (or they act first);
  c-bet = their first flop decision has `Raise` (a bet).
- **Fold to C-Bet**: chance = the player's first flop decision after a
  c-bet (as defined above, by another player) when no other raise came between;
  fold = that decision is Fold.
- **Check-raise**: chance per postflop street = the player checked and a later
  decision on the same street by another player bet, and the player acts again
  on that street; check-raise = that next decision has `Raise`.
- **AF**: postflop bets + raises (Raise true) vs postflop calls (Call, and an
  AllIn that is not a raise). Show `bets/calls` with one decimal; "∞" when calls
  are 0 and bets > 0; "—" when both 0.
- **bb/100** = 100 × NetBB / HostStats.Hands (one decimal). Both count only from batch 3 onward.
- **Win rate / hour** = period-agnostic net money since batch 3 (`HostStats.NetChips`) per hour of
  `SeatedSeconds` (count only while seated and not sitting out); "—" under 10 minutes.
- **Biggest loss**, **Longest win streak** (consecutive hands dealt in with
  Won > 0; reset by a hand with Won == 0), **All-in win %** = AllInShowdownsWon /
  AllInShowdowns (AllIn and WentToShowdown).

## TUI

Dashboard tabs: **Stats** | **Fun** | **Settle up** | **Host** (Host tab only
when `Me.Host`). Fun columns: Player, Bad beats (worst %), Luckiest river (amount
and card), First win, Nemesis (name and chips), and "Your favourite hand" in a
line under the table for the viewer only. Host tab columns, by priority for
narrow screens: Player, bb/100, ₹/hour, VPIP/PFR (from Stats), 3-Bet, AF,
C-Bet, Fold to C-Bet, Fold to 3-Bet, Steal, Limp, Check-raise, Biggest loss,
Win streak, All-in win %. Each % shows "—" with 0 chances; the detail card
(Enter) shows "count/chances" and one-line explanations. The `stats` CLI prints
the Fun table and the Host table too.

## Batch 4: time extensions

Each player gets `Config.Extensions` time extensions (default 3) for one
server run. One extension adds `Config.ExtensionTime` (default 30 s) to the
player's turn clock.

Rules:

- The count belongs to the account, not to the SSH connection. A reconnect
  does not give new extensions. A server restart gives every player the full
  count again. The Room keeps the count in memory only (not in state.json).
- A player can extend only on their own turn while the turn clock runs.
  Otherwise Extend returns ErrCannotExtend. With no extensions left, Extend
  returns ErrNoExtensions. Extensions == 0 disables the feature: Extend
  returns ErrNoExtensions and Me.ExtensionsLeft is 0.
- A player can use more than one extension in the same turn. Each use adds
  ExtensionTime to the current deadline (not to "now").
- Snapshot.ClockTotal is TurnTimeout plus ExtensionTime for each extension
  used in the current turn. It resets at each new turn.
- After an extension, the "hurry" alert can fire again when 5 s or less
  remain on the new deadline (one "hurry" for each deadline, not for each turn).
- The log shows "<name> adds 30s (2 left)" (the seconds come from
  ExtensionTime).
- The room sends a new snapshot to every session after an extension.
- A timeout after an extension works as before: the default action, then
  the player sits out.

TUI:

- `E` uses one extension. It works on the action bar of the player's own
  turn and in the amount editor. It does not work in chat input or on the
  welcome screen, where `e` is a typed letter.
- The action bar shows `E +30s (3)` while the player has extensions and the
  clock runs. With none left, the hint is not shown. The hint and the help
  write ExtensionTime in the same form as the log ("30s", "1.5s"), and do
  not round it.
- The timer bar on the acting seat measures the time left against
  Snapshot.ClockTotal (fall back to Config.TurnTimeout when it is zero). So
  after an extension the bar becomes full again and then shrinks. When the
  seconds label leaves no cell for the bar (10000 s or more in a narrow
  space), the timer bar is not shown.
- An error from Extend shows on the status line, as other errors do.
- The help screen (`?`) and the README key list name `E`.

cmd: the flags `-extensions` (default 3) and `-extension-time` (default 30s).

## Batch 5: buy-in picker

When a player sits down, the player picks the amount to bring.

Server (contract in internal/server/api.go: SitChoice, SitWholeBank,
SitBuyIn, Session.SitWith):

- SitWholeBank: the same as the old Sit. The whole bank goes to the table.
  With a bank of 0, the player buys in for StartingStack.
- SitBuyIn: the player sits with exactly StartingStack.
  - Bank >= StartingStack: StartingStack moves from the bank to the table.
    The rest stays in the bank.
  - 0 < bank < StartingStack: the whole bank moves to the table and the
    player buys the difference (a top-up). BoughtChips += difference and
    BuyIns++ (a top-up counts as one buy-in).
  - Bank 0: a normal buy-in (BoughtChips += StartingStack, BuyIns++).
- Rebuy (busted, seated player) uses the same rule as SitBuyIn: bank first,
  then a purchase for the rest. BuyIns++ only when the player buys chips.
- Net, settle-up and the leaderboard do not change: they already count
  bank + table - BoughtChips.
- Me.Bank shows the chips left in the bank while the player is seated.
- Stand moves the stack back into the bank and adds it to the chips that
  are already there.

TUI:

- `S` with a bank of 0 sits at once with a buy-in, as before.
- `S` with a bank > 0 opens a small picker over the table:

  ```
  Sit down with
    1  Buy-in       1,000      (or: 300 from bank + 700 top-up ₹350)
    2  Whole bank   2,450
  1/2 pick · Esc cancel
  ```

  `1` and `2` sit at once. ↑/↓ moves the highlight and Enter picks it. Esc
  closes the picker. Only these two options exist (no typed amount). The
  top-up text shows the chips to buy and their money value (ChipsPerUnit,
  Currency). With a bank >= StartingStack, option 1 shows
  "1,000 · 1,450 stays in bank".
- The picker closes when a new snapshot gives the viewer a seat. It also
  closes when the bank becomes 0 while it is open (for example, the host
  marks the period settled). The notice line then says "Your bank is now
  empty. Press S to buy in." While a SitWith call runs, the picker stays
  open until the result arrives.
- The "You are watching" line no longer says "you bring your bank of N".
  It says "S Sit down (bank N)".
- The busted "Buy back" hint says "from bank" when the bank covers the
  rebuy, and shows the top-up when it covers only a part.
- The picker fits at 80x24. The help screen and README describe it.

## Batch 6: one-minute clock and a slow run-out

### Turn clock

The default of `-timeout` changes from 30s to 60s. Extensions stay 30s.

### Run-out

When betting ends with two or more live players and fewer than 5 board
cards (players are all-in), the board no longer comes out at once.

Engine (contract: Config.StepRunout, View.Runout, Table.RunoutPending,
Table.DealRunout):

- With StepRunout true, the engine stops at the end of betting. It returns
  the uncalled bet first (as before), sets runoutFrom, and keeps the hand
  live: InHand true, ToAct false, View.Runout true. It deals no card.
- At that moment every live player's hole cards become face up for every
  viewer, and the engine emits one EvShow line for each live player, in
  showdown order ("Alice shows A♠ A♦"). The showdown at the end does not
  print these lines again.
- Each DealRunout burns one card and deals the next street (3 cards for the
  flop, then 1, then 1) and emits EvStreet as before. After the river, it
  runs the normal finish (showdown, pots, Result). Deck order and burns are
  the same as with StepRunout false, so the same deck gives the same board.
- When the last betting ends on the river, nothing changes (no run-out).
- A player who leaves (Stand) during a paused run-out: the same rule as an
  out-of-turn fold today. When only one live player is left, the hand ends
  at once and that player wins. Chips must be conserved.
- When a stand ends a paused run-out, the hand of the winner was face up
  since the run-out start. Result.Revealed holds both cards of the winner,
  and ShowCards returns ErrNotNow for that hand. So the TUI shows no
  "Show your cards?" prompt, and the log gets no second show line.
- With StepRunout false, the behaviour and every existing test stay the same.

Server:

- Config.RunoutDelay (flag `-runout-delay`, default 3s). 0 sets
  StepRunout false.
- When the table has a pending run-out, the room runs no turn clock and
  schedules the next street at now + RunoutDelay. The tick deals it with
  DealRunout, logs the events, and broadcasts. This repeats until the hand
  ends, and then the normal end-of-hand path runs (stats, save, next hand).
- The tick must run while a run-out timer is set (today it returns early
  when no deadline and no next-hand time exist).
- A server stop during a run-out works as a stop during any live hand.
- Stats (bad beat, equity, RunoutFrom) do not change.

TUI:

- While View.Runout is true, the board header says "ALL-IN · RUN-OUT"
  instead of the street name, and every live seat shows its face-up cards.
- The action bar shows no actions, and the status line says
  "All-in. Dealing the board…".
- The rest of the screen works as before.

## Batch 7: admin by credential, the panic key, and hardening

### Admin by credential

- `-admin` takes credentials, not display names. Each comma-separated entry
  is `SHA256:<fingerprint>` or `pin:<login>`.
- The room matches the credential that the session logged in with:
  - `SHA256:` matches `Session.fp` exactly.
  - `pin:` matches the PIN login of a keyless session, but only through
    the account id (B7-2). At `NewRoom`, after `pruneIdle`,
    `adminSet.resolvePINs` finds the account that holds the login with a
    PIN hash (`byLogin`, as a PIN login finds it). `isAdmin` compares the
    session key with these ids. A `pin:` entry without such an account
    makes nobody an admin until the next start: else the first person to
    create that PIN login (any keyless SSH client can) would become an
    admin. A legacy profile with the login and no PIN does not count.
    `Room.IgnoredAdmins` (api.go) lists these entries. The host log warns
    for each one, and the banner shows `pin:<login> (ignored)` and a
    warning. `AccountInfo.HasPIN` lets `accounts` list `pin:<login>` only
    for an account with a PIN.
- A display name never makes a player an admin, because any player can
  change a name.
- A connection from the server machine is still always host and admin.
- `NewRoom` rejects any other entry with an error that wraps `ErrBadAdmin`.
  `main` prints that error and exits with code 64 (`exitUsage`).
- The new host command `stack-overflow accounts [-state path]` prints each
  account with its name, its PIN login and its key fingerprints. The host
  copies a value from it into `-admin`. `ListAccounts` returns `ErrLocked`
  while a server runs. The command then tells the host to stop the server,
  or to look up the fingerprint with `ssh-keygen -lf <key.pub>`.
- The startup banner lists the admins by credential. A key admin shows as
  the account name plus a short fingerprint, when the account exists.
- After `LinkPIN`, a key session belongs to the PIN account, but it logged
  in with the key. Admin follows the credential of the login: only a
  `SHA256:` entry for that key makes the session an admin. A `pin:` entry
  for the account matches only a PIN login. The host lists the key too when
  the player must be an admin from a key login. The legacy `user:` identity
  of the old `Connect` never matches a `pin:` entry.
- `ParseAdmin` (api.go) is the one check of an entry. `-admin` uses it
  when it parses the flag, so a bad entry stops the server before it
  starts (exit code 64). A `SHA256:` entry has exactly 43 base64 characters
  after the prefix, as `ssh-keygen -lf` prints them. The prefix is not
  case-sensitive.
- `ListAccounts` takes the state lock, as `MergeAccounts` does. (`ReadStats`
  takes no lock.) A running server keeps newer accounts in memory than the
  file has, so the list could be wrong. `main` calls `ListAccounts` once
  before `NewRoom` to name the admins in the banner.

### Panic key

- **Keys: F20 and Ctrl+H (B7-3).** Cmd+H never reaches an SSH program:
  macOS hides the terminal window first. So the README maps Cmd+H to the
  F20 escape sequence `ESC [34~`, which Bubble Tea reports as "f20". No
  common keyboard has F20.
  - Ghostty: `keybind = cmd+h=text:\x1b[34~`
  - iTerm2: Key Mappings > Cmd+H > Send Escape Sequence `[34~`
  - kitty: `map cmd+h send_text all \x1b[34~`
  - WezTerm: `SendString '\x1b[34~'`
- F20 is the panic key on every screen, also in a text input.
- Ctrl+U (NAK, 0x15; Bubble Tea "ctrl+u") is the panic key only when no
  text input has focus, the same rule as Ctrl+H. Ghostty sends 0x15 for
  Cmd+Delete by default (`super+backspace=text:\x15`), so Cmd+Delete
  hides the game with no setup. In a text input, Ctrl+U keeps its usual
  job and clears the line.
- Ctrl+H (BS, 0x08; Bubble Tea "ctrl+h") is the panic key only when no
  text input has focus (`model.textFocus`: chat, raise amount, welcome,
  link, rename and the settle-up `yes` field). In a text input, 0x08 is
  Backspace. Many terminals send 0x08 for Ctrl+Backspace (kitty and
  Ghostty in legacy mode, VTE, Windows Terminal), and some send it for
  Backspace. A word delete in the chat must not hide every screen in the
  room. Backspace on macOS terminals sends DEL (0x7f), which Bubble Tea
  reports as "backspace".
- `Session.Panic()`:
  - It adds 1 to the room's panic counter, which every snapshot carries as
    `Snapshot.PanicSeq`.
  - It sends a fresh snapshot to every session.
  - Per-account cooldown: `PanicCooldown` (15 s), else `ErrPanicTooSoon`.
    The TUI shows that error in the status line only when the player is not
    already on the panic screen.
  - The server log (stderr) gets one line with the caller's name. The table
    log and the chat get nothing, so the panic stays anonymous. The server
    package writes the line with the default `charmbracelet/log` logger,
    the same logger as `main`.
- **TUI: panic screen.** It starts when a snapshot carries a `PanicSeq`
  higher than the last one that the model saw. The first snapshot of a
  connection is the baseline, so a player who joins later sees nothing.
  - **Phase 1 (1 s):** a full-screen notice in the middle of the screen:
    `🤫  Shh! Someone is coming!`. It uses a tea.Tick of 1 s.
  - **Phase 2: decoy.** The whole screen looks like a dull developer
    terminal. It is a plain shell prompt that runs `go test -v ./...` on an
    invented `inventory-service` module, with RUN/PASS lines and package
    timing lines. A new line comes about every 700 ms. The decoy loops the
    script when it ends. It uses only default colours, and it has no poker
    word, no card, no chip count and no player name.
  - When it is the viewer's turn, the decoy shows one quiet line at the
    bottom, with the seconds left on the clock:
    `--- WAIT  TestCheckoutFlow (45s)`. This line is the only hint.
  - While the panic screen is up, the model sends no desktop notification
    (OSC 9) and rings no bell, because a popup gives the game away.
  - **Exit:** any key except a panic key (Ctrl+H or F20) ends the panic
    screen and shows the table again. That key does nothing else, so a
    stray "f" does not fold. A panic key on the panic screen does nothing. A mouse event or a focus event
    does not end it. A window resize redraws it.
  - A new panic during phase 2 does not restart phase 1.
  - While the panic screen is up, the window title is
    `inventory-service — zsh`. The exit sets the table title again.
  - Each phase tick carries a generation number. The exit changes it, so a
    tick from an old panic does nothing.
- The game continues during a panic: the clock runs and the clock acts for
  a player who does not act.

### Hardening

The batch 7 audit lists the backend, build and reliability fixes. Each fix
has a test or a reason in its commit message. A fix keeps every contract
in api.go, except that a fix can add to a contract.

- **SEC-1, weak PINs and silent guesses.** `CreatePINAccount` refuses the
  PINs that people choose most with `ErrWeakPIN`: four equal digits, a run
  up or down, a repeated pair (ABAB), `2580`, `0852`, `1004` and the years
  `1900`-`2099`. `WeakPIN` (api.go) is the same check; the SSH dialog uses
  it before it asks for the PIN again. A PIN that exists stays valid. Each
  wrong PIN (`CheckPINFrom` and `LinkPIN`) writes a host log line with the
  address and a table log line (`Wrong PIN for <name> (<n> in the last
  hour)`). A `LinkPIN` that adds a key writes a host log line with the key
  and the address, and the table line `A new SSH key now logs in as
  <name>`. The new host command `stack-overflow unlink SHA256:...`
  (`UnlinkKey`) removes a key. It refuses to remove the only way to log in.
  `accounts` already lists the keys.
- **SEC-2, a loop of new keys.** `uniqueName` builds the set of taken names
  once, so one connect costs O(accounts), not O(accounts²). `byKey` and
  `byLogin` do not sort the ids. An *idle* account (a key account that is
  `fresh`, not `Named`, with no PIN and no settings) is not saved: a new
  connect does not save it, `diskView` leaves it out, and `NewRoom` removes
  such accounts from an older file. The welcome screen calls `SetName` on
  Enter and on Esc, so a real player is never idle after the first screen.
  One remote address (`ConnectOptions.Addr`) can make at most 20 new key
  accounts per hour (`ErrTooManyKeys`). The host and an empty address have
  no limit.
- **SEC-3, lock-out by wrong PINs.** The short lock counts per login *and*
  remote address (host part): 5 wrong PINs in 10 minutes lock that pair for
  10 minutes. A second guard per login counts all addresses: 20 wrong PINs
  in 1 hour lock the login for 1 hour. So a prankster cannot keep the owner
  out from another computer, and a guesser on many computers still hits a
  limit. `CheckPINFrom` (api.go) takes the address; `CheckPIN` is the same
  with an empty address. Each lock writes a host log line with the address.
- **SEC-4, look-alike names.** `nameTaken` and `uniqueName` compare
  `skeleton(name)`: `nameKey`, then a small map from Cyrillic and Greek
  letters (and `ı`, `ɑ`, `ɡ`) to the Latin letters that they look like.
  Stored names do not change. Digits that look like letters are not in the
  map.
- **REL-1, idle sleep.** On macOS, `run` starts `caffeinate -i -s -w <pid>`
  and logs a warning when it cannot. `scripts/serve.sh` also runs
  `caffeinate -ims` while it runs.
- **REL-2 and OPS-3, silent save failures.** `save` gives each result to
  `noteSave`. The first failure, and each new failure text, goes to the
  host log (stderr) and the table log; the first save that works after a
  failure says so. `Room.SaveErr` (api.go) returns the result of the last
  save. After `Run` returns, `main` prints `room stopped; state saved` only
  when the final save worked. Else it prints `state NOT saved` and exits
  with code 1.
- **REL-4 and OPS-1, SIGHUP and crashes.** `run` stops on SIGHUP as on
  Ctrl+C and SIGTERM. The server ignores SIGPIPE, so a closed log pipe
  cannot kill it before the save. A panic in a room command does not save:
  the state in memory can be half-changed, so the last save stays on disk.
  `Run` then releases the lock and the callers (`ErrRoomClosed`) and panics
  again. `scripts/serve.sh` starts the server again after a crash (2 s
  pause; it stops after 5 fast crashes in a row, on exit 0 and on exit 64),
  writes `~/.stack-overflow/server.log` with a time on each line, and sends
  exactly one SIGINT to the server for the first Ctrl+C, SIGTERM or SIGHUP.
  A later SIGHUP sends nothing. A second Ctrl+C or SIGTERM sends a second
  SIGINT, and that SIGINT stops the server at once (the forced stop).
- **B7-1, exit codes.** The Go runtime exits with code 2 after an
  unrecovered panic or a fatal error, and the re-panic of `Run` is such a
  crash. So bad flags, a bad `-admin` entry and bad host command arguments
  exit with 64 (`exitUsage`, EX_USAGE of sysexits.h), not 2.
  `scripts/serve.sh` stops only on 0 and 64, and starts the server again
  after 2 like after any other crash.
- **OPS-2, backups.** `backupState` copies the state file to
  `state.json.<UTC time>.<why>.bak` through `writeAtomic` and keeps the
  newest 10. It runs at each start (a failure is a host log warning),
  before a settle (a failure refuses the settle), and before `merge` and
  `unlink` (a failure stops the command). The `.v<N>.bak` migration copies
  do not count. The README has backup and restore steps.
- **OPS-4, flags.** `parseServerFlags` checks seats 2-10, sb > 0, bb >= sb,
  stack >= bb > 0, port 1-65535, chips-per-unit >= 1 and an IP address or
  `localhost` for `-host`, before any file work (exit code 64). `run` binds
  the port first and prints the banner only after the bind.
- **Build and version (with OPS-1).** The banner and `-version` show
  `main.version` (set by `make` with `-ldflags`), else the VCS revision
  from `debug.ReadBuildInfo`. `make build` writes `bin/stack-overflow.new`;
  `make install` renames it over `bin/stack-overflow` in one step.
- **OPS-6.** The README asks for Go 1.27.4, the `go` line of `go.mod`.
- **money-1, the money rate on restart.** The state keeps `chips_per_unit`
  and `currency` of the open period. At start, a period with chips, buy-ins
  or hands keeps its saved rate when the flags differ, and the host log and
  the banner say so. Else the period takes the flags. A settle records the
  rate in `PastPeriod.ChipsPerUnit`, and the next period takes the flags.
  `ReadStats` uses the saved rate. `Room.Config` (api.go) returns the rate
  in use at start.

## Batch 8: start key, hand rankings, card stability

### Start key (G)

- `Config.ManualStart` makes the room wait for a start. `main` turns it on
  by default. The new flag `-autostart` turns it off and gives the old
  behaviour.
- A room starts with `Snapshot.Waiting` true. It deals no hand while it
  waits, even with 9 players seated.
- Any seated player presses **G** to call `Session.Start()`:
  - Not seated: `ErrStartNotSeated`.
  - Fewer than 2 players can play (seated, not sitting out, chips > 0):
    `ErrStartNeedsTwo`.
  - Otherwise the first hand starts after min(NextHandDelay, 3 s). The
    table log gets one line, `<name> started the game`.
  - `StartedBy` names that player until the first hand is dealt.
- After a start, hands follow one another as before.
- When a hand is due but fewer than 2 players can play, the room goes back
  to `Waiting`. A new start is then necessary, so players can regroup
  after a break.
- TUI:
  - While `Waiting`, the status line says
    `Waiting to start · N seated · press G when everyone is in`.
  - A spectator who is not seated sees `Sit down with S. A seated player starts with G.`
  - The footer and the help list show G only when it is useful.
  - The error text of `ErrStartNotSeated` and `ErrStartNeedsTwo` shows in
    the status line.

### Hand rankings box

- **Full mode:** the right panel (Chat/Log/Players) becomes shorter. A
  "HAND RANKINGS" box fills the bottom right, under the panel, at the panel
  width. The panel keeps at least 8 lines. If there is no room for both,
  the box drops the examples first, and then it hides.
- **Compact mode:** there is no box. The existing best-hand hint under the
  viewer's cards stays as it is.
- The box lists the 10 poker hands from best to worst, each with a short
  example. Use rank letters only (T = ten), with no suit symbols:

  | # | Hand | Example |
  |---|---|---|
  | 1 | Royal flush | A K Q J T, one suit |
  | 2 | Straight flush | 9 8 7 6 5, one suit |
  | 3 | Four of a kind | Q Q Q Q |
  | 4 | Full house | K K K 7 7 |
  | 5 | Flush | any 5, one suit |
  | 6 | Straight | 8 7 6 5 4 |
  | 7 | Three of a kind | 8 8 8 |
  | 8 | Two pair | J J 4 4 |
  | 9 | Pair | A A |
  | 10 | High card | none of the above |

- When the viewer has hole cards in a live hand, the box marks the row of
  the viewer's best hand now (hole cards plus the board; preflop it is
  Pair or High card). It uses the same evaluator as the best-hand hint, so
  the two always agree. A line at the top reads `You: Two Pair`.
- The box never uses any other player's cards.
- The key **I** shows or hides the box for this session. The default is
  shown.

### Card stability

Two players reported that their cards "changed" during a hand. The server
log shows no crash or restart at that time. The rules below are
invariants. Tests check them, and the investigation records its result
here.

- During one hand (one `HandNumber`), each viewer's own hole cards never
  change after the deal. The board cards only grow: each snapshot's board
  starts with the board of the snapshot before.
- The cards that a seat shows always belong to that seat's player, also
  after a stand, a sit, a reconnect, a rename, a LinkPIN, a run-out, a
  show or a rabbit hunt.
- After a hand ends, the old hand stays on the screen until the next deal.
  Rabbit-hunt cards look different from dealt cards, and a log line names
  them. The next deal is clear: the board empties and the log says
  `── Hand #N ──`.

#### Result of the investigation

What caused the report:

- No card changed inside a hand. The server and engine path is ruled out.
  `TestCardStability` (server) drives random hands and events (sit, stand,
  sit out, reconnect, second connect, rename, LinkPIN, run-out, show,
  rabbit hunt, panic, rebuy, G) with ManualStart off and on. It checks every
  snapshot against the invariants above. Mutations that rewrite the board
  or leak rabbit cards make it fail.
- The TUI drawing path is ruled out. `TestDrawnCardsMatchSnapshot` and the
  run-out and result tests draw a 9-seat table from every seat and as a
  spectator, in full and compact mode. Each seat box draws only the cards
  of its own SeatView, and the board draws in order.
- The most likely cause is an unclear hand boundary. After a fold-around
  the board is empty, so the next deal changed only a small title and the
  two hole cards. The "next hand in" countdown was hidden when a rabbit
  line showed. Rabbit cards from other players filled the board. The hint
  mark changed the card edge during the hand. A player who drops for a
  short time comes back to a new hand.
- A second, possible cause on some clients (for example old Windows
  consoles): a glyph that the client draws wider than the server measures
  it makes a full-width line wrap. Old cells then stay on the next row.

What changed:

- `internal/server/cardstab_test.go`: the property test, with a
  `pushHook` in `Session.push` (nil in production).
- `internal/tui/cardstab_test.go`: drawn cards equal the snapshot cards at
  every seat rotation, in a run-out and after a hand; a sequence test of
  one hand and the next deal.
- The felt title of a result always holds the countdown:
  `RESULT · Hand #N · next hand in Ns`. The `H rabbit hunt` hint, the
  rabbit label and a split pot can no longer push the countdown out.
- The viewer's cards show `Hand #N` during a hand. During the result they
  are dim and say `last hand · #N`. A new hand number shows the notice
  `Hand #N · new cards` for 2 s, clears the screen and draws
  `── Hand #N ──` in the log.
- The card edge never changes. The hint underlines only the cards that make
  the hand category (a Pair marks 2 cards, no kickers), the same category
  as the hand rankings box. No starting-hand tiers.
- Rabbit cards keep a dashed edge in every form, and the felt says
  `rabbit · not dealt`. The log line names the hunter.
- The SSH server turns auto-wrap off (`ESC[?7l`) before the first frame
  and on (`ESC[?7h`) when the program ends.
- `clean` (chat and names) removes variation selectors, the keycap mark,
  the zero width joiner, skin tones, regional indicators and tag
  characters. It also drops a grapheme cluster whose grapheme width is not
  the sum of its rune widths. Indic vowel signs and accents stay.
- The room saves the hand number at each deal, so a restart after a crash
  never deals the same hand number again.

## Batch 9: a folded player can show at the end

- A player who folds can show one or both hole cards, but never during
  the hand. The cards show only after the hand ends.
- **After the hand** (the result pause), a player who folded and is still
  seated presses 1 (left card), 2 (right card) or 3 (both). This is the
  same key set as the NoShowdown winner's show. The engine puts the cards
  in `Result.Revealed` and logs `<name> shows <cards>`. The seat box shows
  the cards with the note `folded · shown`.
- **During the hand**, after the fold, the same keys store the choice.
  Nothing shows yet. The status line says
  `You will show A♠ K♦ when the hand ends · press 3 again to cancel`.
  When the hand ends, the room calls the engine show for each stored
  choice, in seat order, before the first snapshot of the result. The
  log then has the show lines right after the result lines.
- Same key again cancels. Another key changes the choice.
- The footer shows `1 2 3 Show` only when a show is legal: after the hand
  for the NoShowdown winner and for folded players whose cards are not
  all shown, or during the hand for a folded player.
- A stored choice is lost when the player stands or leaves the seat. A
  disconnect keeps it until the hand ends, because the seat stays until
  then.
- Players who reach showdown already show their cards. Nothing changes for
  them.
- Stats do not change. A show is not an action.
- While a show is legal for a folded player, that player's own seat draws
  the own hole cards face up but dim, with the word `folded` (or `Fold`
  after the hand). Only that player sees them: the engine gives the cards
  only to the owner's view, and the TUI draws them only in the viewer's
  own seat. So the player knows which key shows which card.
- The show prompt names the card of each key, for example
  `You folded. Show your cards?  1 A♠  2 K♦  3 both`. When one card is
  shown, the prompt names only the other card. The NoShowdown winner's
  prompt (`You win. Show your cards?`) names the cards too.
- The show prompt comes before the sit-out and the waiting lines of the
  status line, so that the footer hint `1 2 3 Show` always has a prompt.
  When it fits, a dim tail follows: ` · you are sitting out`,
  ` · waiting for players` or ` · waiting to start`. After all cards are
  shown, the old line comes back.
- A compact seat with a one-card show tries `folded · shown`, `folded`,
  then `shown`. When no mark fits, the seat draws only the cards (for
  example `10♦ ░░`). The card back already says that the player showed
  one card. The seat never draws a cut word such as `sho…`.
## Batch 10: rabbit hunt limit and "you would have had"

### Limit: 3 rabbit hunts for each player

- `Config.RabbitHunts int`: the number of rabbit hunts that each account
  can do in one server run. 0 means no limit (the old behaviour, so the
  old tests do not change). `main` sets 3 with the new flag
  `-rabbit-hunts` (default 3).
- The room counts per account, in memory only, like the time extensions.
  A reconnect keeps the count. A server restart resets it.
- `Session.RabbitHunt()` returns `ErrNoRabbits` ("no rabbit hunts left")
  when the caller has used all of them. The count goes up only when the
  hunt succeeds.
- `Me.RabbitsLeft int` is the number left (0 when Config.RabbitHunts is 0,
  and the TUI then shows no count).
- TUI: the hint reads `H rabbit hunt (2 left)`. With 0 left, the hint goes
  away. H then shows the error in the status line.
- The banner line: `3 rabbit hunts for each player (key H)`.

### "You would have had"

- After a rabbit hunt, each player who was dealt into that hand sees, only
  on their own screen, the best hand that their own 2 hole cards make
  with the full board: the dealt board plus the rabbit cards. The players
  who folded see it too.
- The server computes it per session, from the hole cards that the room
  keeps for each key (`Room.holes`), with the same evaluator as the
  best-hand hint (`cards.HandValue`):
  `Snapshot.Me.RabbitHand` (type `RabbitHand`: `Category`, `Hand` such as
  "Flush, Ace high", and `Best`, the 5 best cards). It is zero when
  there is no rabbit board for the last hand, or when the viewer was not
  dealt in.
- The value goes ONLY into the snapshot of that player's own sessions.
  It is never in the shared log, in Result, in another player's snapshot,
  or in stats.
- The TUI shows it next to the rabbit label on the felt, for example
  `┆rabbit · not dealt┆  You would have had: Flush, Ace high`, with the
  5 cards marked. In compact mode, it shows one line under the board. The
  rankings box marks that row with a hollow marker and `Would have: Flush`.
- It goes away at the next deal.

### Build notes

- The felt is at most 46 cells wide, so the line and the label do not fit
  on one line. The line goes on its own line, right under the rabbit
  label, in full mode and in compact mode. The felt gets one more line.
  At 9 seats and 100x30 the table still fits.
- In a narrow felt the line gets shorter, in this order: "You would have
  had: Flush, Ace high", "Would have had: Flush, Ace high", "You would
  have had: Flush", "Would have: Flush". Then the end is cut.
- The room keeps `Room.holes` after the hand ends. `dealtHoles` replaces
  them at the next deal. `Room.holesHand` is the number of the hand of
  those cards. The room computes `Me.RabbitHand` only when
  `Result.HandNumber` is that number, so old cards never make a line.
- The room refuses `Config.RabbitHunts < 0` with `engine.ErrBadConfig`.
- The 5 cards get the same underline as the best-hand hint (`hlHint`), on
  the board, on the rabbit cards and on the own cards.

### Batch 10 audit

The audit of 279ee25 found these issues. Each code fix has a regression
test in an `audit10_test.go` file or in `keepalive_test.go`.

- **P1, an old binary in use.** `bin/stack-overflow` came from 90e7be7,
  before the reset fix 3324ea4, and `scripts/serve.sh` runs that file.
  This is an operation step, not a code change: the host runs
  `make install` from this commit before the next game night. The README
  tells the host to run `make install` after each new commit, shows how to
  read the commit of the binary, and says that other files in `bin/` are
  not in use. The fix did not replace or delete any file in `bin/`.
- **P2 and F1, the old bank after a reset.** `migrateDir` used only "the
  new host key exists" as the sign of an earlier import. A reset that
  deleted the whole folder, or a custom `-hostkey`, then copied the old
  bank again. Now the old bank comes over at most one time. After each run
  with the default state path and an old bank, `migrateDir` writes the
  markers `~/.office-poker/.copied-to-stack-overflow` and
  `~/.stack-overflow/.copied-from-office-poker`. While one exists, the
  bank never comes over. The host key still comes over when it is
  missing. A folder from an older import gets the markers at its next
  start.
- **P3, a reset while the server runs.** The room keeps all banks in
  memory, and each save writes them back, so a deleted `state.json` comes
  back. The new host command `stack-overflow reset -yes` (`ResetState` in
  api.go) takes the state lock, so it refuses while a server runs. It
  moves `state.json` to `state.json.<UTC time>.reset`. That name does not
  end in `.bak`, so `pruneBackups` never removes it. Without `-yes`, the
  command only tells what it does. With the default path, it also writes
  the old-bank markers.
- **F3, the import docs.** README "Files" and §8 above describe the real
  rules now. The README has a "Start fresh (reset)" section with the
  order: stop the server first, then `reset -yes`, and keep the host key.
- **stale-win-on-new-occupant.** `seatInfo` matched `Result.Winnings` and
  `Result.Shown` only by seat. Between hands, a new player in the seat of
  the winner then showed "wins N" and the old hand name. Now an entry
  counts only when the seat was dealt in (`dealtIn`) and the player id of
  the entry is the id of the player in the seat (`samePlayer`; an empty id
  of an old fixture still counts). `revealed` uses the same `samePlayer`.
- **F2, no keepalive.** A client that stopped reading (a Wi-Fi drop
  without a TCP close, or a frozen client) stayed online with its seat
  until the TCP stack of the host gave up, after many minutes on macOS.
  The new `keepAlive` middleware sends `keepalive@openssh.com` with
  want-reply every 15 s (`defaultKeepAlive`). When no answer comes in
  30 s (`defaultKeepAliveWait`), it closes the connection, and the room
  marks the player away as for any disconnect. Each SSH client answers
  this request (a failure answer also counts). `options.keepAlive` and
  `options.keepAliveWait` are for tests; there are no flags. The README
  now says that the server sees a dropped network within 45 s, and
  suggests `ssh -o ServerAliveInterval=15` for the players.
- **F8, `make check` at 279ee25.** `batch2_test.go` compared `Me` with
  `!=`. Batch 10 (acd3f42) already changed it to `reflect.DeepEqual`, so
  `go vet ./...` and `make check` pass. No new change was necessary.

### Final check before the first game

- **SIGHUP during the final save.** After the first Ctrl+C, `run` stopped
  all signal catches, so that a second Ctrl+C kills the process at once.
  A SIGHUP then had its default action too. A tmux pane or a terminal
  window that closes right after the Ctrl+C sends that SIGHUP, and it
  killed the server during the final save: the live check found a
  `.state.json.*.tmp` file and an old `state.json`. Now `run` catches
  SIGHUP and does nothing with it from the first signal until the process
  exits. A second Ctrl+C or SIGTERM still kills the process at once.
  `TestSIGHUPAfterCtrlCSaves` runs the server as a separate process, sends
  SIGINT and then SIGHUP every millisecond, and expects exit code 0, the
  `state saved` line and no temporary file. It failed before the change.
- **SIGHUP to `scripts/serve.sh` during the final save.** The fix above
  did not cover `scripts/serve.sh`. The script runs the server in its own
  process group (`set -m`), so a closed terminal window or tmux pane sends
  its SIGHUP to the script, not to the server. `on_signal` sent a SIGINT
  to the server for each INT, TERM or HUP. The second SIGINT came after
  the server stopped its catches, and it killed the server during the
  stop (exit code 130). A closed window sends SIGHUP two times (from the
  kernel and from the shell, or from tmux), so a close with no Ctrl+C
  also killed the server before the final save. Now `on_signal` sends a
  SIGINT only for the first signal. After that, a SIGHUP sends nothing,
  and only a second INT or TERM sends the forced SIGINT, with a log line.
  `TestServeScriptSIGHUPDoesNotStopTheSave` runs `scripts/serve.sh` with a
  fake server that has the signal rules of `run` and a 1 s save. It sends
  INT then two HUPs, HUP then HUP, and TERM then HUP, and expects the save
  and exit code 0. It failed before the change.
  `TestServeScriptSecondCtrlCForcesTheStop` checks the forced stop.
- **Double log lines after a closed terminal.** The live check of the fix
  above found each line after a window close two times in `server.log`.
  bash keeps a failed write to the closed terminal in its output buffer,
  and the next write to the log file writes that line again. `stamp` and
  `note` now write through `out`. After the first failed terminal write,
  `out` writes only to the log file, and it writes the old buffer to
  `/dev/null`. `TestServeScriptClosedTerminalDoesNotDoubleLogLines` gives
  the script a stdout that is open only for reading, so each terminal
  write fails, and expects each line one time in the log. It failed
  before the change.

## Batch 11: highlight new chat messages

- A chat message from another player is highlighted for 5 seconds after
  it reaches this screen. The highlight then goes away without any key
  press.
- **Highlight:** the whole message (all of its wrapped lines) gets a soft
  background colour that works in dark and light terminals, and a `▌`
  marker at the left edge. In a terminal with no colour, the line is bold
  and keeps the marker.
- **Clock:** the TUI uses the time when its model first saw the message,
  not `ChatLine.At`, so a clock difference between the server and the
  client does not matter. The messages in the first snapshot of a
  connection get no highlight.
- **Own messages** get no highlight.
- **Where:** the chat panel in full and compact mode. When the chat tab
  is not open, the existing unread count shows on the tab. In addition,
  the tab name "Chat" uses the highlight style for the same 5 seconds.
- The panic screen shows no highlight. A message that comes during the
  panic is highlighted for 5 seconds after the player leaves the panic
  screen, if it is still within its 5 seconds. Otherwise it gets no
  highlight.
- A tick message ends the highlight. The TUI starts it only while a
  highlight is on screen, so an idle screen sends no extra frames.
- The key a player presses, scrolling, and new snapshots never extend a
  highlight.

## Batch 12: P copies the screen to the clipboard

- `P` (or Shift+P) on the table screen sends the player's current screen
  to the player's own clipboard. When the help shows, P closes it and
  copies the table.
- **Text:** `View()` before the notice, with the escape codes removed,
  the spaces at the end of each line removed, and the empty lines at the
  top and the bottom removed. It sits in a ``` block with a newline at
  the end.
- **Transport:** a new field `tui.Alert.Clipboard`. The SSH layer writes
  OSC 52 (`ESC ] 52 ; c ; <base64> BEL`) through the same locked writer
  as the frames, so it never comes inside a frame. Base64 has no control
  characters. Text over 256 KiB is not sent. Clipboard alerts have their
  own busy flag, so a bell does not drop a copy.
- **Notice:** "Screen sent to your clipboard · paste with Cmd+V (not in
  the Mac Terminal app)". The terminal gives no answer to OSC 52.
- **Not in:** a text input, the chat, the raise editor (P is the pot
  preset), the panic screen. With no alert hook, P shows an error notice.
- **Help:** the row `M N I P  profile · alerts on/off · hand rankings ·
  copy screen`, so the help still fits 80×24.

## Batch 13: P makes a PNG screenshot with a link

Batch 15 changes the link: the path is `/<token>` with 10 characters
(50 bits), not `/s/<token>.png` with 80 bits. Batch 15 also sends every
link to the chat. See "Batch 15" below.

Batch 12 (the clipboard text) is replaced. The pasted text did not keep
its shape: apps draw the suit and box characters at other widths, or as
emoji. Batch 13 removes `tui.Alert.Clipboard` and the OSC 52 code.

### What the player sees

- `P` (or Shift+P) on the table screen. The same screens as batch 12:
  not in a text input, the chat, the raise editor, or the panic screen.
  With help open, P closes it and shoots the table.
- The TUI takes `View()` at the key press (before any new notice), with
  the size, the background (`Renderer.HasDarkBackground()`) and the
  title `Stack Overflow — <name>` (plus ` · hand #N` during a hand).
  It calls `Options.Shot` from a `tea.Cmd`, never in `Update`.
- While the shot is made, the notice says `Screenshot…`. Then the notice
  says `Screenshot: <url> · Cmd+click to open` for 60 seconds, or until a
  new notice replaces it. The link must never be cut: when the line is
  too narrow, the notice shows only the URL; under that width, the URL
  is still shown in full (the footer can cut the rest of the line, not
  the URL). Also put the last URL in the help screen? No: keep it simple.
- One shot every 3 seconds for each session; a second P within 3 s shows
  `One screenshot every 3 seconds`. Only one shot runs at a time for
  each session.
- An error (nil hook, render error, store error) shows
  `Screenshot failed: <reason>` as an error notice.
- The help row stays `M N I P  profile · alerts on/off · hand rankings ·
  screenshot` (fits 80x24).

### The PNG (internal/shot, Render)

- A terminal cell grid: parse SGR from the view (x/ansi has a parser),
  with 16 colours (one palette for dark, one for light), 256 colours
  (xterm), 24-bit colours, bold (brighter and heavier), faint (mixed
  with the background), italic (may draw as regular), underline,
  reverse, reset. Ignore other escapes (OSC, cursor moves).
- Font: Go Mono (`golang.org/x/image/font/gofont/gomono` and its bold),
  at a size that gives a crisp image on a Retina screen (about 2x: a cell
  of about 18x36 px). Every rune that the TUI can draw must render: box
  drawing and block elements are drawn by code; suits ♠♥♦♣ and the
  other symbols come from Go Mono; a rune that no font has is drawn as
  an empty box, never dropped (so the columns hold). A test lists every
  non-ASCII rune in internal/tui/*.go (not tests) and checks each one
  draws something.
- A cell holds a whole grapheme cluster. A combining mark (for example
  in the name "Adébáyọ̀" or "n̈") stays with the rune before it, also when
  x/ansi gives it as its own sequence. The renderer joins what NFC can
  join. Go Mono has no combining marks, so the code draws the common
  ones (in U+0300-U+036F) with their spacing forms (for example "´" for
  U+0301), over or under the base. Marks can reach into the margin. A letter that Go Mono lacks, for example "ọ"
  or "ế", is drawn from its NFD parts. A cluster with a mark that the
  code cannot draw (or an emoji sequence) is one empty box. Joiners and
  variation selectors have no ink. A mark with no rune before it on its
  line gets a cell of its own, on a space.
- Wide runes (East Asian wide, emoji in a player name) take 2 cells
  (`ansi.StringWidth` rules).
- The window frame: a title bar (dark or light to match), three dots
  (red, yellow, green) at the left, the title in the middle, a margin
  of one cell around the grid, rounded corners optional.
- Speed: a 188x55 frame renders in under 300 ms on the laptop. PNG size
  for that frame stays under 2 MB (use the best-speed or default
  compression; flat colours compress well).

### Serving (Store, cmd/stack-overflow)

- New flag `-shot-port` (default 2280; 0 turns screenshots off, and then
  Options.Shot is nil and P says screenshots are off). The HTTP server
  listens on `-host` at that port, with read/write/idle timeouts, a
  header size limit, and only `Store.Handler()`. A bad port (outside
  0-65535, or equal to -port) exits with code 64 like other bad flags.
  When the port is busy, the server logs a warning and runs without
  screenshots (the SSH game must still start).
- The banner prints `Screenshots: http://<lan-ip>:2280` (or `off`).
- The link uses the address that the player's SSH client connected to
  (`s.LocalAddr()`), so a player on the Wi-Fi gets 192.168.1.20 and the
  host gets 127.0.0.1. IPv6 goes in brackets.
- Store limits: TTL 30 minutes, 200 shots, 64 MiB; the oldest go first.
  Put keeps a copy of exact size: the bytes from Render can have a
  backing array of almost 2x their length, and the limit counts bytes.
  Expired shots are removed on put and on get (no extra goroutine
  needed, or one that stops with the server).
- The file name: `stack-overflow-<name>-<yyyymmdd-hhmmss>.png`, with only
  [a-z0-9-] kept.
- Shutdown: the HTTP server stops (Shutdown with a short timeout) when
  the SSH server stops; `poker down` still stops everything.
- The hole cards of the player are in their own shot. Nobody else can
  find the link: the token has 80 random bits, the handler never lists
  shots, and the log never prints a token.

## Batch 14: share a screenshot in the chat

Batch 15 replaces the private/shared rule of this section, its notices
and the key `V` (fix section). The `public` frame (no notice line, no
bank, no rabbit hunt offer) and the 60 s notice for the other viewers
stay. See "Batch 15" below.

Every player can still press P (batch 13). New: when the picture shows
nothing private, the server also posts its link in the table chat.

### When a shot is shared

The TUI decides at the key press, from the snapshot that the frame shows
(not later, when the PNG is ready). The shot is **private** (link only for
the player, as in batch 13) when any of these is true:

1. A hand is live (`Table.InHand`). This includes an all-in run-out.
2. `Me.RabbitHand` is set: the "You would have had" line is on screen.
3. The frame shows a hole card of the viewer that the other players do
   not see now: for example the viewer folded or mucked, and their own
   seat still shows their cards on their own screen. Cards that went to
   the showdown, or that the player showed with 1/2/3, are public. Check
   in the TUI and the snapshot how the own seat draws the cards between
   hands, and compare with what a spectator's snapshot shows for that
   seat. The rule is: **the shared PNG never shows a card that a
   spectator cannot see at that moment.** If the TUI cannot be sure,
   the shot is private.
4. Any other text on the table screen that only this viewer sees (check
   the screen for such text, for example a best-hand hint under own
   cards, or "Hand #N · new cards"). The help box (P closes it first),
   the chat and the log are public.

Some viewer-only text does not make the shot private. Instead, the
shared frame is drawn without it (the TUI draws the frame again with
`model.public` set):

- The notice line ("Hand #N · new cards", the link of an earlier shot).
- The viewer's bank (`Me.Bank`, no other snapshot holds it): " · bank N"
  in the header of a viewer with no leaderboard row, "(bank N)" or
  "(you buy in for N)" after "S Sit down", and "from bank" or the top-up
  split after "B Buy back in for N". The net in the header stays: the
  leaderboard shows it.
- The rabbit hunt offer "H rabbit hunt (N left)" (`Me.RabbitsLeft`) in
  the board box and the key hints. The frame shows no H offer at all,
  because its presence alone tells whether a hunt is left.

The buy-in picker, the profile box (it shows the bank) and the dashboard
are never in a frame: P does nothing in the picker and the dashboard,
and closes the profile box first.

Otherwise the shot is **shared**.

### What happens

- **Shared:** after the hook returns, the TUI calls
  `Session.ShareShot(links.Table)` in the same `tea.Cmd`. The player's
  notice: `Screenshot shared in the chat: <links.Own> · Cmd+click to
  open`. If ShareShot fails (rate limit), the notice says
  `Screenshot: <url> (not shared: <reason>)`, and the link is not lost.
- **Private:** the notice is as in batch 13, with the reason:
  `Screenshot (only you see it, a hand is on): <url>` or
  `Screenshot (only you see it, your cards are on it): <url>`. The URL is
  never cut; the words go first when the line is narrow (as batch 13).
- **Other players:** a chat line with `Shot` from another player shows
  in the chat panel as `<name> shared a screenshot` and the link on the
  next line (cut with … if the panel is narrow; the notice is the place
  to click). When a new one arrives (not in the first snapshot of a
  connection, not the viewer's own), the viewer gets the notice
  `<name> shared a screenshot: <url> · Cmd+click to open` for 60 s, unless
  the viewer types (chat, rename) or is on the panic screen (then no
  notice; the chat line is enough). The batch 11 highlight applies to the
  chat line as to any message.
- `Links.Table` uses the office-network address that the banner shows,
  found again for each shot (the Wi-Fi address can change). The host's
  own link stays 127.0.0.1, but the chat gets the office address, so
  the other players can open it.
- ShareShot validates the link (ErrBadShot): it starts with "http://",
  has no space or control character, and has at most 120 bytes. It uses
  the chat rate limit. The chat ring keeps the line like any other
  message; after 30 minutes the link gives 404 (the store TTL).
- The 404 page body says: `This screenshot expired or does not exist.`

### Batch 14 fix: no cut link in the chat panel

- A player Cmd+clicked a shared link in the chat panel and got 404. The
  panel cut the link with `…`, and the terminal opened the cut text.
- The chat panel now shows the link only in full. When it does not fit,
  the line says `V shows the link`.
- New key `V`: the last link notice (own or shared) shows again for 60
  s. After 30 minutes (the store TTL), V says the link expired. With no
  link, V says that P takes a screenshot.
- The help row is `M N I P V  profile · alerts · hand rankings ·
  screenshot · its link` (fits 80x24).

## Batch 15: every screenshot goes to the chat, after the hand

The host asked for a simpler rule. Batch 15 replaces the private/shared
rule of batch 14 and the V key.

### The rule

- P works at any time on the table screen (the same screens as batch 13).
- The player gets the own link at once in the notice line, as now.
- The link always goes to the chat:
  - When no hand is live: at once.
  - When a hand is live: the server keeps it, and posts it when that hand
    ends, together with the result (`Session.ShareShot` returns
    later=true). The order of the lines is the order in which the links
    reach the server (see "Order of the lines" below).
- A picture that a player takes during the hand shows the own hole cards
  (also folded ones). It goes to the chat only after the hand, like the
  show choice after a hand. This is the host's choice: the player
  decides by pressing P.
- The shared frame still leaves out the own bank and the rabbit hunt
  offer (the batch 14 fix `public`); that stays.
- Remove: the private decision `shotPrivate` and its reasons and
  notices, the key V, `lastShotLink`, `shotLinkKeyHint`, and their tests
  and docs. The help row goes back to `M N I P  profile · alerts on/off ·
  hand rankings · screenshot`.

### Notices for the player

- No hand live: `Screenshot shared in the chat: <url> · Cmd+click to open`.
- Hand live: `Screenshot: <url> · goes to the chat when the hand ends`.
- ShareShot error (chat rate limit, ErrShotsWaiting): `Screenshot: <url>
  (not shared: <reason>)`. The link is not lost.
- The URL is never cut (batch 13 rules).

### Short links that fit the chat panel

- Path `/<token>` with a 10-character token (50 bits), for example
  `http://192.168.1.9:2280/k3jq7xw2mf` (34 characters; 35 with
  192.168.1.20). With a TTL of 30 minutes and at most 200 shots, a guess
  is not practical on the office network.
- The chat panel draws the link line with no indent. When the link does
  not fit, the line says `(link too long for this panel)` in dim text,
  never a cut link. Check the widths of the chat panel in full mode at
  140, 160 and 188 columns and in compact mode, and report them; the
  usual office links must fit at 160 columns and wider.
- The other players still get the 60 s notice with the whole link when
  a new shared line arrives (batch 14 rules: not the own line, not the
  first snapshot, not while typing or on the panic screen). Lines that a
  hand end posts are new lines, so they get the notice too.

### Server

- `Room` keeps the waiting links in order: (session key, name, url).
  They post at the end of the hand, in the same step that logs the
  result, before the next deal. A server stop drops them. Use the name
  of the player at the time that the link reaches the server.
- The waiting links do not use the chat rate limit when they post; the
  press does (so a press during a hand counts as a chat message then).

### Batch 15 build notes

- `Session.ShareShot` checks the link (ErrBadShot) first. During a live
  hand (`handLive` and `Table.InHand`, also a run-out) it checks the cap
  (ErrShotsWaiting; a refused press does not use the rate limit), then
  the rate limit, and keeps the link. `endHand` posts the waiting links
  after the events of the hand are in the log. Every way that a hand
  ends goes through `endHand`: a showdown, a fold, the end of a run-out,
  a stand-up or a leave that ends the hand. The room has no table reset
  while it runs (`ResetState` works only on a stopped server).
- The chat panel widths (inner, in cells): full mode 26 at 100 columns,
  38 at 140, 42 at 160 and wider (the panel stops at 46). Compact mode
  uses the whole width. A highlighted line loses one cell to the
  marker. So a 35-character link fits in full mode at 140 columns and
  wider. The longest IPv4 link (39 characters, port 65535) fits at 160.
- A panel that is narrower than `(link too long for this panel)` shows
  `(link too long)`.
- Order of the lines. A link reaches the server (`Session.ShareShot`)
  when its picture is ready, not when the player pushes P. The PNG takes
  about 0.1 s to draw at 188x55, and less for a small screen. So when
  two players push P less than about 0.1 s apart, the line of the
  smaller screen can come first. The links of one player always keep
  the order of the pushes: one player has one shot at a time, and one
  every 3 seconds. The contract gives `ShareShot` no press time, so the
  room cannot sort by press. The order "in which the links reach the
  server" is the rule; nothing is lost, cut or posted at a wrong time.
- A waiting link of a player who changes the name during the hand keeps
  the old name. The TUI finds the own line by name, so that player gets
  the notice of the other viewers for the own line.

## Batch 16: pre-move (check/fold and call any)

A player in the hand can choose the action before the turn comes. The
room plays that action when the player's turn comes, after a short delay
(see "Pre-move delay" below). So a player who knows the action does not
wait for the turn.

### The keys

- The keys store a pre-move only when all of these are true: a hand is
  live, no run-out waits, the player is in the hand (dealt in, not
  folded, not all-in), and it is not the player's turn.
- `F` stores the pre-move Check/Fold. At the turn, the room checks when
  a check is legal, else it folds. This is the same action as
  `DefaultAction`.
- `C` (or `K`) stores the pre-move Call any. At the turn, the room checks
  when a check is legal, else it calls. The engine limits the call to
  the stack, so a short player goes all-in.
- Same key again cancels. The other key changes the choice.
- On the player's turn, `F` and `C` fold and check or call as before.
- The footer status line while the player waits:
  `Waiting for Priya · 9s · Pre-move: Call any (40 now) · C again cancels`.
  `(40 now)` is the amount to call now. The line omits it when that
  amount is 0. When the call takes the whole stack, the line shows
  `(50 now, all-in)`. For Check/Fold: `Pre-move: Check/Fold · F again cancels`.
  A narrow terminal gets a shorter form. The line must fit at 80x24 and
  must never wrap.
- The own seat box shows one line, `call any` or `check/fold`, where a
  side line fits.
- The key hints row, in the hand before the turn:
  `F check/fold · C call any`. The two hints are a pair: a narrow footer
  shows both hints or neither.
- A fast second press of the same key cancels the pre-move, also before
  the snapshot of the first press comes. The TUI uses the kind that it
  sent until a snapshot can show the answer, and it sends the calls in
  the order of the presses.
- The help screen has no spare line at 80x24. The `F` and `C` rows
  therefore also give the action before the turn.

### The rules

1. With `Config.PreMoveDelay` 0, the server plays the pre-move in
   `Room.step`, at the same point where it plays `DefaultAction` for an
   away player. Then no turn clock and no turn alert come. With a delay
   (the default is 1s), the turn starts as a normal turn and the tick
   plays the pre-move when the delay ends (see "Pre-move delay"). The log
   shows the normal action line, for example `Bob calls 40`. The other
   players cannot see that a pre-move existed or fired.
2. A pre-move fires one time only. The room deletes it before the engine
   action. When the engine refuses the action, the turn of the player
   starts as normal.
3. A pre-move is for one street. A new street deletes every pre-move.
4. The room also deletes a pre-move when the hand ends or a new hand
   starts, when the player acts (`Session.Act`), when the player folds or
   goes all-in, when the player stands
   up or leaves the seat, when an admin marks the period settled, and
   when the player links a PIN profile (the old key and the new key). A
   disconnect during the hand also deletes it.
5. The away rule wins. When an away (disconnected) player gets the turn,
   the room deletes the pre-move and plays `DefaultAction`, also for
   Call any.
6. Only the owner sees the pre-move: `Me.PreMove` in the owner's
   snapshot, as `Me.ShowAtEnd`. No seat data and no log line show it.
7. The server refuses a pre-move that is not valid. The TUI does not send
   one in these cases. A key press can reach the server just after the
   turn came, so the TUI must accept the refusal.
8. A pre-move is a normal action for the engine and for the stats. It is
   not a timeout: the player does not sit out after it.

### Contract (additions to server/api.go)

- `type PreMove int`, with `PreMoveNone` (the zero value),
  `PreMoveCheckFold` and `PreMoveCallAny`.
- `Me.PreMove PreMove`. The server fills it only in the owner's
  snapshot. It is `PreMoveNone` when the player has no pre-move.
- `func (s *Session) SetPreMove(k PreMove) error`. It is not a toggle.
  The same kind again keeps the pre-move. Only `PreMoveNone` cancels,
  and a cancel always returns nil. The other kind changes the pre-move.
- `ErrCannotPreMove`: no live hand, a run-out, the caller is not dealt
  in or folded or is all-in, it is the caller's turn now, or the kind is
  unknown.
- `Config.PreMoveDelay time.Duration` (added with the pre-move delay):
  the pause from the start of a turn to the play of the pre-move. 0 plays
  it at once. NewRoom refuses a negative value.
- The TUI `session` interface (tui/model.go), `fakeSession` and
  `nopSession` get `SetPreMove`.

### Server

- The bodies are in internal/server/premove.go.
- `Room.preMoves map[string]preMove` keeps the pre-moves by account key,
  as `away` and `showAtEnd` do. Each entry keeps the kind, the hand
  number and the street. The map is in memory only.
- At the start of each `step`, `prunePreMoves` deletes all pre-moves
  when no hand is live or a run-out waits. It also deletes each
  pre-move whose hand or street changed, or whose player is no longer
  in the hand with chips (`liveWithChips`). This covers a new street, a
  fold, an all-in and the fold of a stand-up.
- In `step`, the away check comes first: `dropPreMove`, then
  `actDefault`. Next, `firePreMove` plays the pre-move. It picks Check
  when a check is legal. Else it picks Call for Call any and Fold for
  Check/Fold. Then it calls `newTurn`, as `actDefault` does. With
  `PreMoveDelay` 0, step calls `firePreMove` at once, and `setClock` and
  `setTurn` do not run for that player. With a delay, step runs
  `setClock` and `setTurn` as for a normal turn, and then
  `schedulePreMove` starts the delay timer.
- `endHand`, `startHand` and `markSettled` delete all pre-moves.
  `standUp`, `linkPIN` (the old key and the target key) and
  `handleClose` (a disconnect during the hand) call `dropPreMove`.

### Pre-move delay

Before the delay, a pre-move played in the same instant as the turn
came. The other players saw an action with no thinking time, so they knew
that a pre-move existed. The delay hides it: the turn looks like a normal
turn, and the action comes about 1 second later.

- Flag `-premove-delay duration`, default `1s`, help text "pause before a
  pre-move plays (0 plays it at once)". A negative value is an error, as
  for the other duration flags. The value goes to
  `Config.PreMoveDelay`. The start banner does not show it, as it does
  not show `-runout-delay`.
- `Room.preMoveAt` is the time at which the pre-move plays.
  `Room.preMoveFor` is the key of the player, and `Room.preMoveSeq` is
  the `turnSeq` of the turn that started the delay. This is the same
  timer method as `runoutAt` and `nextHandAt`: a time field, a check in
  `tick`, and the early return of `tick` knows the field.

The rules:

1. When the turn comes to a player with a stored pre-move and the delay
   is more than 0, the turn starts as a normal turn: the seat shows the
   turn, `setClock` starts the turn clock and `setTurn` starts the turn.
   Then `schedulePreMove` sets `preMoveAt` to now plus the delay.
2. When `preMoveAt` comes, `tick` calls `playDuePreMove`. It plays the
   pre-move only when the player to act is `preMoveFor`, the turn is
   still the turn `preMoveSeq`, and the player is not away. The play is
   `firePreMove`: the same choice of Check, Call or Fold, one time only,
   the normal log line, then `newTurn`. The tick runs once each second,
   so with the default of 1s the play comes 1 to 2 seconds after the turn
   starts.
3. The owner of the pre-move gets no turn alert and no bell for this
   turn. The turn alert comes from the server: `Room.alertFor` sets
   `Snapshot.Alert` to `"turn"` when `turnSeq` changes for the player to
   act, and the TUI (`alertCmd`) rings the bell for that cue. While the
   delay timer runs for the player, `alertFor` marks the turn as cued
   and returns no cue. The TUI also sends no bell while `Legal` is set
   and `Me.PreMove` is not `PreMoveNone`. A cancel during the delay
   gives no turn alert either, because the player is at the keyboard.
   The `"hurry"` alert still comes after a cancel.
4. An own action wins. `Session.Act` deletes the pre-move of the player
   after each action that the engine takes, also outside the delay. So a
   pre-move cannot play later in the same street, after a raise of
   another player gives the turn back.
5. During the delay the player can cancel (`SetPreMove(PreMoveNone)`).
   The turn is then a normal turn with the clock that runs already. A
   new or changed pre-move on the own turn is still refused with
   `ErrCannotPreMove`. A time extension (`handleExtend`) is an own
   decision too: it calls `dropPreMove`, which deletes the pre-move and
   stops the timer, so the pre-move does not play after the extension.
6. A disconnect during the delay: the away rule acts at once
   (`DefaultAction`), as before. `handleClose` calls `dropPreMove`, which
   also stops the timer.
7. The room stops the timer each time the pre-move goes or the turn
   moves: a play, an own action, a cancel, a disconnect, a stand-up, the
   end of the hand, a new hand, a new street (`prunePreMoves`), a settle
   and `linkPIN`. `dropPreMove` stops the timer when it is for that key;
   `clearPreMoves` deletes all pre-moves and stops the timer;
   `prunePreMoves` stops the timer when the pre-move of its player is
   gone. `schedulePreMove` stops the timer when another player must act.
   The check of the key and the `turnSeq` at the play makes sure that
   the timer never plays a pre-move for another player or another turn.
8. The turn clock runs during the delay. The delay is shorter than any
   sane turn clock. One tick can find both times due (a slow tick). Then
   `tick` runs the earlier one first; at the same time, the timeout runs
   first. Only one action comes for the turn. The timeout deletes the
   pre-move before the timeout action. A played pre-move calls
   `newTurn`, which clears `clockFor`, so the timeout then finds no clock
   of the turn and does nothing; the next player gets a full clock.

The TUI, on the own turn while the delay runs (`Legal` is set and
`Me.PreMove` is not `PreMoveNone`):

- The action bar starts with `Pre-move: Call any · playing… · C cancels`
  (or `Pre-move: Check/Fold · playing… · F cancels`) in place of `YOUR
  TURN`. The shorter forms are `Pre-move: Call any · C cancels`, `Call
  any · C cancels`, then `Call any…`. `Check/Fold…` is wider than `YOUR
  TURN`, so the last form for Check/Fold is `Pre-move…`. The TUI tries
  the forms with the E hint first, so the bar fits and shows the E hint
  at each width where the normal turn bar does. At 90 columns and more,
  the bar shows the cancel key. The buttons stay. After a key press that
  acts, the bar shows `YOUR TURN` and `sending…`, as before.
- The key of the stored pre-move cancels it and does not act
  (`waitingKey`): `F` for Check/Fold, `C` or `K` for Call any. Before
  this rule, `F` sent a real fold, also when a check was free. The turn
  then continues as a normal turn. The other key acts: for example, `C`
  with a Check/Fold pre-move checks or calls.
- `R` and `B` (the amount editor), the first `A` (the all-in arm) and `E`
  (a time extension, only when the E hint shows) send
  `SetPreMove(PreMoveNone)` first (`stopWaitingPreMove`). Without the cancel, the pre-move plays 1 to 2
  seconds later: it closes the editor, or it uses the turn after the
  extension.
- The TUI uses `Me.PreMove` from the room for this state, not the kind
  of a `SetPreMove` call with no answer yet. A key press that comes to
  the room after the turn starts gets `ErrCannotPreMove`, so the turn is
  a normal turn with the bell. The one exception is a cancel with no
  answer yet: the room always accepts a cancel, so the wait ends in the
  TUI at once. The bar shows `YOUR TURN`, and the next press of the key
  acts.
- The preview has three fixtures for this state:
  `pre-move call any, playing`, `pre-move check/fold, playing` and
  `pre-move call any, playing, short stack`.

### Batch 16 build notes

- Tests: internal/server/premove_test.go has one test for each rule
  (`TestPreMove...`). Two code changes that break the feature made the
  tests fail: no pruning, and the pre-move before the away check.
- The card stability test (internal/server/cardstab_test.go) has a
  `preMove()` op with its own random source, so the random sequence of
  the other ops does not change. The invariant `checkPreMove` checks
  each snapshot: `Me.PreMove` is for the hand and the street of the
  stored entry, the player is in the hand and must still act, and it is
  not the player's turn.
- A disconnect deletes the pre-move. A player who connects again before
  the turn sees `PreMoveNone` and must choose again.
- Pre-move delay tests: internal/server/premovedelay_test.go
  (`TestPreMoveDelay...` and `TestPreMoveOwnActionDeletes`). Each test
  failed once with a code change that breaks its rule, for example: no
  `preMoveAt` in the early return of `tick`, no alert check in
  `alertFor`, no `dropPreMove` in `Session.act`, and the pre-move check
  before the timeout in `tick`. The old tests in premove_test.go use a
  delay of 0, so they still check the play at once.
  `TestPreMoveDelayEarlierThanTimeout` (both times due in one tick, the
  pre-move first) failed with the timeout always first, and
  `TestPreMoveDelayTimeoutFirst` failed with the pre-move always first.
  `TestPreMoveDelayExtend` failed with no `dropPreMove` in
  `handleExtend`.
- The card stability test runs 2 of 3 seeds with the default delay of 1s
  and each third seed with a delay of 0. `checkPreMoveTimer` checks each
  snapshot: the timer runs only for the player to act, in the turn that
  started it, while that player holds a pre-move, with no more than the
  delay left. The owner gets no alert while it runs. `checkPreMove`
  accepts `Me.PreMove` on the own turn only while the timer runs.
- TUI tests: internal/tui/batch16_test.go (`TestPreMovePlayingBar`,
  `TestPreMovePlayingBarWidths`, `TestPreMovePlayingNoBell`,
  `TestPreMoveMyTurnUnchanged`, `TestPreMoveWaitingKey` for the cancel
  key, and `TestPreMoveWaitingDecisionKeys` for R, B, A and E during the
  delay). Each new test failed once with a break of its rule: no
  `waitingKey`, no cancel in `openRaise`, `allIn` or `extend`, no cancel
  key in the leads, and no end of the wait at a cancel with no answer.
- cmd/stack-overflow/main_test.go: `TestPreMoveDelayFlag`.

## Batch 17: table settings

The host can change the buy-in and the blinds in the game, while the
server runs. Before batch 17, only the flags `-stack`, `-sb` and `-bb` set
them, at the start. The host changes them before the game starts or
between hands. A change lasts until the server stops. Each start uses the
flags, or their defaults: a buy-in of 1,000 chips (₹200 at 5 chips for
₹1) and blinds of 5/10.

This batch prepares the rooms feature (GitHub issue #3: each room has a
name, blinds, a buy-in and seats). `TableSettings` is the unit that a room
will own. The room of today has one set.

### The key

- `U` opens the "Table settings" overlay. Only an admin can open it:
  the host, or a player whose credential is in `-admin` (`Me.Admin`, the
  same check as "Mark everything settled"). `Me.Host` alone does not open
  it.
- The reason for `U`: no other key of the table screen uses it. It is a
  plain ASCII letter at the same position on QWERTY, QWERTZ and AZERTY, so
  it works in every terminal. It is far from the action keys F, C, R, B
  and A, so a host who pushes the wrong key does not act by mistake. The
  build does not use Ctrl+S or Ctrl+Q, because they are terminal flow
  control, and it does not use Ctrl+H, because Ctrl+H is the panic key.
- For a player who is not an admin, `U` does nothing: no box, no notice,
  no hint and no help row.
- During a live hand, also during a paused run-out, the key does not open
  the overlay. The notice line says `✗ Settings: wait for the hand to
  end.`. When a hand starts while the box is open, the box closes with the
  same notice, so the action keys work again. A running call keeps the box
  open until its answer comes. When that answer is an error and a hand is
  live, the box closes with the same notice.
- The overlay fits at 80x24 and wider. It uses the style of the sit
  picker and draws over the middle of the table. The title is uppercase,
  as in the other boxes ("SIT DOWN WITH", "MY PROFILE"). The 80x24 render
  of the "settings box, typed values" fixture:

  ```
  ╭─ TABLE SETTINGS ───────────────────────────╮
  │                                            │
  │   Buy-in              2,000  chips = ₹400  │
  │   Small blind            10                │
  │ ▸ Big blind             20▏                │
  │                                            │
  │ ↑/↓ choose · 0-9 type · Enter save         │
  │ ⌫ delete · Esc cancel                      │
  ╰────────────────────────────────────────────╯
  ```

- Keys in the box: `↑`/`↓`, `Tab` and `Shift+Tab` choose a line and wrap
  at the ends. The first digit replaces the number, and the next digits go
  after it, to 9 digits. `⌫` and Ctrl+H delete one digit (in the box,
  Ctrl+H is not the panic key; F20 still is). Ctrl+U clears the line. A
  paste types each digit. Other keys do nothing, so a table key cannot act
  behind the box.
- The overlay starts with the live values (`Snapshot.Settings`). The money
  value of the buy-in changes as the host types.
- Enter with the same values closes the box with the notice `› No change
  to the table settings.` and sends no call. Else Enter first runs
  `CheckTableSettings` at the money rate of the open period
  (`Settle.ChipsPerUnit`; the rate rule only for a new buy-in, as in the
  room). A failure stays in the box. Else Enter sends
  `Session.SetTableSettings`, and the box shows "Saving…" until the answer
  comes. A server error shows in the overlay, and the overlay stays
  open. When the call succeeds, the overlay closes. Esc closes it with no
  change.
- The admin help screen lists the key. The help at 80x24 has no spare
  line, so the key goes into the `D` row: `D / U       stats · fun ·
  settle up · host (Tab, Enter) / table settings`. The footer of an admin
  shows the hint `U settings` between hands only. It is the first hint to
  go from a narrow line.
- Preview fixtures (preview_batch17.go): "settings box, defaults",
  "settings box, typed values", "settings box, error", "settings box,
  saving" and "settings box, between hands".

### The rules

1. Only an admin can change the settings (`ErrNotAdmin`).
2. The room refuses a change while a hand is live, also during a paused
   run-out (`ErrHandLive`, "wait until the hand ends"). Between hands
   (the result on the table, the next-hand pause) and before the first
   hand, a change is legal. The next hand starts with the new blinds.
3. The values must pass `CheckTableSettings` at the money rate of the
   open period. The `ErrBuyInUnit` rule applies only when the buy-in
   changes (`unitRate`). So when the open period keeps an other rate from
   the state file, the admin can still change only the blinds. The rules,
   in the order of the checks:
   - The small blind is 1 or more (`ErrSmallBlind`).
   - The big blind is the same as the small blind or more
     (`ErrBigBlind`).
   - The big blind is 1,000,000 or less (`ErrBlindsHigh`).
   - The buy-in is 10,000,000 chips or less (`ErrBuyInHigh`).
   - The buy-in is 10 big blinds or more (`ErrBuyInLow`). The error adds
     the smallest legal buy-in: `: use 200 chips or more`.
   - The buy-in is a multiple of `ChipsPerUnit`, so the money of one
     buy-in is a whole number of units (`ErrBuyInUnit`). The error adds
     the step: `: use a multiple of 5 chips`.
4. The same values again return nil, before the check of the values.
   The room writes nothing and logs nothing.
5. A change stands up every seated player, also the admin, players who
   sit out and players who are busted. No hand is live, so no chips are
   in a pot: each stack goes back to the bank of its player, as with a
   normal stand-up between hands (`standUp`). No chips are made or lost,
   and `BoughtChips`, the standings and settle-up do not change. Then
   every player sits again at the new stakes: the next `SitBuyIn`, a sit
   with a bank of 0, the next `Rebuy` and the next top-up use the new
   buy-in. The next hand posts the new blinds. The header and the sit
   picker show the new values at once. See "Held seats" below.
6. The room writes one log line for everyone. When the change stood up at
   least one player, the line is, for example, `dhruv changed the stakes
   to 10/20, buy-in 2,000 chips (₹400). Everyone sits again.`. The room
   does not log the "stands up" line of each player. When nobody sits,
   the line names only what changed, for example `dhruv set the buy-in
   to 2,000 chips (₹400) and the blinds to 10/20`. Chips use groups of
   3. The ₹ amount uses Indian groups (₹1,23,456).
7. The room saves the state file (the banks of the players who stood
   up) and sends a snapshot to every session. The state file does not
   keep the settings (see "The settings and a restart").
8. Settle-up and the stats count `BoughtChips`, the chips that each
   player bought. They do not count a number of buy-ins. So a change in
   the middle of a period keeps the balances correct. Example: Bob buys
   in for 1,000 chips (₹200), the host changes the buy-in to 2,000, and
   Carol buys in for 2,000 chips (₹400). The period then has ₹600 of
   purchases.

### Held seats

After a change, the room holds the old seat of each player that it stood
up ("held seat"). The holds are in memory only (`Room.held`, by account
key).

- The room holds a seat only for a player with a session at the change.
  A seated player without a session gets no hold, because nobody can
  answer. That seat is free at once.
- Nobody else can sit in a held seat. `freeSeat` skips it, so `Sit(-1)`
  and `SitWith(-1, …)` of another player take the next free seat. When
  all free seats are held, the result is `ErrTableFull`. A seat number
  that the room holds for another player gives `engine.ErrSeatTaken`.
- The holder sits again with `SitWith(-1, …)`, and -1 takes the held
  seat. The holder can also pick another free seat by number.
- The hold ends when:
  - the holder sits, in any seat;
  - the holder calls `Session.ReleaseSeat` (Esc in the box: the holder
    watches);
  - the holder calls `Stand` (it then returns nil);
  - the session closes (`handleClose`);
  - an admin marks the period settled (`MarkSettled`);
  - `LinkPIN` switches the account (both accounts lose a hold).
- A next change keeps a hold of a player who did not sit again, with the
  new stakes and the name of the new admin in the notice. Players who sat
  again get a new hold.
- The owner's snapshot shows the hold: `Me.Resit` is a `*ResitNotice`
  with `By` (the name of the admin), `Settings` (the new stakes) and
  `Seat` (the held seat). It is nil when the room holds no seat for the
  player. No other snapshot and no log line shows a hold. For the other
  players, a held seat shows as an empty seat.
- The next hand waits until 2 players sit again. The normal rules apply:
  with `-autostart` the next-hand timer starts when 2 players can play;
  without it, the room goes back to the Waiting state, and a seated
  player pushes `G`. The change clears a next-hand timer that runs
  (`scheduleNextHand` sees fewer than 2 players), and the tick checks
  `CanStartHand` again before a deal. A held seat is not an engine seat,
  so it never counts as seated.

### The STAKES CHANGED box

- When `Me.Resit` is not nil, the sit picker of sitpick.go opens by
  itself. It is the same picker with the same options, details and keys,
  with the title `STAKES CHANGED` and two heading lines. The 80x24 render
  of the "stakes changed box" fixture:

  ```
  ╭─ STAKES CHANGED ────────────────────────────╮
  │ dhruv changed the stakes:                   │
  │ blinds 10/20 · buy-in 2,000 chips (₹400)    │
  │                                             │
  │ ▸ 1  Buy-in  2,000 · 1,450 stays in bank    │
  │   2  Whole bank  3,450                      │
  │                                             │
  │ 1/2 pick · ↑/↓ move · Enter sit · Esc watch │
  ╰─────────────────────────────────────────────╯
  ```

- 1, 2 and Enter call `SitWith(-1, …)`, so the room puts the player in
  the held seat. Esc closes the box and calls `ReleaseSeat`. With an
  empty bank, the box has only option 1, because "Whole bank 0" would buy
  a full buy-in too, and the box does not close for the empty bank.
- A narrow box puts the blinds and the buy-in on two lines. Each heading
  line is cut to the width of the box.
- The main footer line is `Stakes changed: sit again with 1 Buy-in 2,000
  2 Whole bank 3,450`. The hints are the hints of the picker, with `Esc
  watch`.
- The box does not take the keys from an open text input or another box
  (chat, the amount editor, the settings box, the profile box, the
  dashboard, a question). `Update` checks after each message
  (`syncResit`), so the box opens as soon as that mode ends. The box
  closes the help. The panic screen keeps the box closed until it ends.
- The TUI keeps the notice that the player answered (`resitSeen`): after
  a sit or Esc, the same notice does not open the box again. A snapshot
  without a hold clears it, so the next change opens the box again. A
  failed sit opens the box again, because the seat is still held. `S`
  opens the box again while the room holds the seat, also with an empty
  bank.
- The box closes when the hold ends from elsewhere (for example, a
  settle) and when the player sits.
- The admin who changed the stakes from a seat: the settings box closes
  on success as before, and then the STAKES CHANGED box opens.
- The footer of the settings box says `Table settings · the next hand
  uses them · seated players sit again`.
- Preview fixtures (preview_batch17.go, `resitFixtures`): "stakes changed
  box", "stakes changed box, long admin name", "stakes changed box, empty
  bank" and "stakes changed box, admin".

### Contract (additions to the api.go files)

- server/api.go:
  - `type TableSettings struct { SmallBlind, BigBlind, BuyIn int64 }`.
    `BuyIn` is the chips for each buy-in, rebuy and top-up, the same value
    as `Config.StartingStack`.
  - `const MaxBuyIn = 10_000_000` and `const MinBuyInBigBlinds = 10`.
  - `ErrSmallBlind`, `ErrBigBlind`, `ErrBlindsHigh`, `ErrBuyInHigh`,
    `ErrBuyInLow` and `ErrBuyInUnit`. Compare them with `errors.Is`,
    because two of them come wrapped.
  - `func CheckTableSettings(ts TableSettings, chipsPerUnit int64) error`.
    A `chipsPerUnit` of 0 or less means 1.
  - `func (s *Session) SetTableSettings(ts TableSettings) error`.
  - `type ResitNotice struct { By string; Settings TableSettings; Seat
    int }` and the field `Me.Resit *ResitNotice`.
  - `func (s *Session) ReleaseSeat() error`. It returns nil also when the
    room holds no seat for the caller.
  - The doc comments of `SitWith`, `Stand` and `SetTableSettings` name
    the held seat rules.
  - `Snapshot.Settings TableSettings`: the live settings. They are the
    same values as `Snapshot.Config.SmallBlind`, `.BigBlind` and
    `.StartingStack`.
- engine/api.go: `func (t *Table) SetBlinds(sb, bb int64) error`. It
  returns `ErrHandRunning` during a hand or a paused run-out. It returns
  an error that wraps `ErrBadConfig` when sb is 0 or less or bb is less
  than sb. The next hand posts the new blinds, and `View` shows them at
  once. A hand that ended keeps its own big blind in `Result.BigBlind`.
- The TUI `session` interface (tui/model.go), `fakeSession` and
  `nopSession` get `SetTableSettings` and `ReleaseSeat`.

### Server

- The bodies are in internal/server/settings.go. The held seats are in
  internal/server/resit.go. `SetBlinds` is in internal/engine/blinds.go.
- `setTableSettings` changes the engine blinds and `r.cfg`, so
  `Snapshot.Config` is live. `Room.Config` stays the config of the
  start: the flag values.
- Every place that shows or uses the buy-in or the blinds reads the live
  value: `cfg.StartingStack` for the buy-in, rebuy and top-up, and the
  engine view for the blinds.
- The comment "Buy-in money = StartingStack / ChipsPerUnit" in api.go
  now says to use the live `StartingStack`.

### The settings and a restart

- The settings are in memory only. A change with `U` lasts until the
  server stops. The state file does not keep the settings, and the next
  start uses the flags `-sb`, `-bb` and `-stack`, or their defaults
  (blinds 5/10, a buy-in of 1,000 chips = ₹200 at 5 chips for ₹1). The
  user chose this rule: each start of the server has known stakes.
- A test build of this batch saved the field `table_settings` in the
  state file. `json.Unmarshal` ignores a field that `state` does not have,
  so the room, the offline commands and `reset` read such a file with no
  error. The room uses the flags, and the next save drops the field.
- The banner shows the flag values, as before this batch.

### Batch 17 build notes

- The flag check uses the same rules (`CheckTableSettings`) as the game.
  This replaces the OPS-4 rule "stack >= bb" (batch 7 hardening). Now
  `-stack` must be 10 x `-bb` or more, 10,000,000 or less, and a multiple
  of `-chips-per-unit`. `-bb` must be 1,000,000 or less. Each message
  starts with the name of the flag, for example `-stack: the buy-in must
  give a whole amount of money: use a multiple of 3 chips (got -sb 5 -bb
  10 -stack 1000 -chips-per-unit 3)`. The accepted case `-sb 1 -bb 1
  -stack 1` in hardening_test.go is now `-stack 10`.
- The check runs once, at the parse, before the server touches a file
  or a port (`checkTable`, then `checkSettings`). The values of `-sb`,
  `-bb`, `-stack` and `-chips-per-unit`, with the default of each flag
  that the host did not pass, must pass `CheckTableSettings`. So `-bb
  200` alone stops the server with exit code 64 and `-stack: the buy-in
  must be 10 big blinds or more: use 2,000 chips or more (got -sb 5 -bb
  200 -stack 1000 -chips-per-unit 5)`, and `-chips-per-unit 3` alone
  stops it with the "use a multiple of 3 chips" message. The next line
  is `Type "stack-overflow -h" to see the flags.`.
- After a settle, the new period takes the money rate of the flags. A
  live buy-in from `U` that is not a multiple of that rate stays in use
  until the host changes it or the server stops. This occurs only when
  the open period kept an other rate from the state file. The admin can
  still change only the blinds (rule 3).
- The flag check uses the rate of `-chips-per-unit`. An open period with
  chips can keep an other rate from the state file (`pickRate`). Then the
  buy-in can be a multiple of the flag rate and not of the room rate. The
  server starts, and the start screen shows a note from `buyInRateNote`,
  for example `Note: the buy-in of 1000 chips is not a multiple of 3
  chips, so a buy-in costs ₹333.33.` The flag check stays at the flag
  rate, because that rate applies to the next period.
- Tests for the held seats: internal/server/resit_test.go has a test for
  each rule of "Held seats", with a check that the banks plus the stacks
  of all accounts do not change. internal/tui/resit_test.go tests the
  box. A break of the code for each test made that test fail.
- Tests: internal/server/batch17_test.go has a test for each rule above,
  for the settle-up across a change from 1,000 to 2,000, for a restart
  after a change (`TestTableSettingsNotSaved`: the restart uses the
  flags, and the state file has no settings), for an old state file, and
  for a state file with the field `table_settings`
  (`TestStateFileWithTableSettingsLoads`). internal/engine/blinds_test.go
  tests `SetBlinds`. cmd/stack-overflow/settings_test.go tests that a
  restart after a change uses the defaults (`TestRestartUsesTheFlags`),
  the flag rules with the messages and the hint, and that a bad mix
  stops the server before it makes a file
  (`TestFlagSettingsStopBeforeFiles`). `TestTableSettingsKeptRate` tests
  a change of only the blinds at a kept money rate.

## Batch 18: friendly game

The host can switch the table to a "friendly game" in the TABLE SETTINGS
box (key `U`). In a friendly game, nothing counts: the players play with
play chips, and no hand changes the money or the stats. The user chose
"nothing counts" over "the stats count and the money does not".

The friendly game is a field of `TableSettings`. A room owns its
`TableSettings` (batch 17), so each room of the rooms feature (GitHub
issue #3) can be a friendly game or a real game.

### The rules

1. `TableSettings.Friendly` starts and ends a friendly game.
   `Session.SetTableSettings` takes it with the rules of the stakes: only
   an admin (`ErrNotAdmin`), not during a hand or a paused run-out
   (`ErrHandLive`), and the same values again return nil and change
   nothing. The rules for the blinds and the buy-in are the same in both
   modes. A change of only `Friendly` keeps the live stakes, so the room
   does not check them again.
2. A change of `Friendly`, alone or with the stakes, is a real change:
   `resitAll` stands up every seated player, the room holds the seats of
   the players with a session, and `Me.Resit.Settings` carries
   `Friendly`. `resitAll` runs before the mode changes, so each stack
   goes to the bank of the old mode: a real stack to the real bank, a
   play stack to the play bank.
3. The mode is in memory only, as the stakes are. Each start of the
   server is a real game. The state file has no field for it.
4. Play chips. While a friendly game runs, the room keeps a play ledger
   for each account key (`Room.play`, type `playLedger`): the play bank,
   the number of free buy-ins and the play chips that the room gave. It
   has the same shape as the money fields of `account`.
   - `Room.book` returns the ledger of the live mode: the play ledger in
     a friendly game, else the account. The interface `chipBook` (`bank`,
     `take`, `deposit`) is the one code path of a sit, a rebuy, a top-up
     and a stand-up in both modes.
   - A sit, a rebuy and a top-up use the rules of a real game
     (`planSit`, `planStack`): the play bank first, then free play chips
     for the rest. `SitWholeBank` with an empty play bank gives a free
     buy-in. The real `Bank`, `BuyIns`, `BoughtChips` and `TotalBuyIns`
     do not change.
   - A stand-up puts the play stack in the play bank.
   - `Me.Bank` is the play bank in a friendly game, so the sit picker,
     the rebuy line and the `S` key of the TUI use one rule in both
     modes.
   - The TUI sits with `SitWithMode`, which carries the mode that the
     screen showed. When the host started or ended a friendly game
     before the sit arrives, the room refuses the sit with
     `ErrModeChanged`. Thus a sit that the player saw as free play chips
     never buys real chips. A rebuy needs no check: a change of the mode
     stands up every player, so a late rebuy finds no seat.
   - The end of a friendly game deletes every play ledger (after
     `resitAll`). A restart deletes them too.
   - `MarkSettled` settles the real money only. It stands everyone up,
     so the play stacks go to the play banks, and the play ledgers stay.
   - `LinkPIN` adds the play ledger of the old key to the play ledger of
     the account (`Room.movePlay`) and deletes the old one. The play chips
     of the player stay theirs, and the play nets still sum to zero. This
     is the simplest correct rule: the old account goes away, and a
     merge loses no chip.
   - A friendly hand does not change the account, so a key stays fresh
     and can link after it put chips in the live hand and stood up.
     `standUp` keeps those chips in `Room.leftInHand` under the old key.
     `LinkPIN` moves that entry to the account too. Thus the leaderboard
     of the live hand shows a net of 0 for the account, and the play nets
     still sum to zero until the hand ends.
5. Nothing counts. `startHand` keeps the mode of the deal in
   `Room.dealtFriendly`, and `endHand` reads it. A hand of a friendly
   game calls neither `recordHand` nor `applyHand`. So no field of an
   account changes: no `handStats`, no fun stats (bad beats, luckiest
   river, nemesis, first win, favourite hand), no `HostStats` (NetBB,
   NetChips, streaks, all-in showdowns), no `PeriodHands`, no best hand
   and no biggest pot. `accrueSeated` does not add the time of a friendly
   game to `SeatedSeconds`. The hand counter goes on and stays
   monotonic. Rabbit hunts and time extensions work as in a real game.
6. Crash safety. `tableChips` returns the real chips on the table. In a
   friendly game it returns no chips: every chip on the table is a play
   chip, and every real stack is in the real bank, because the change
   stood everyone up. So `diskView` never adds a play chip to a real
   bank, and the state file holds only real chips. A crash in a friendly
   game loses the play chips and keeps the real banks exactly.
   `seatChips` is the old `tableChips`: the chips of each seat, in both
   modes. Only the leaderboard uses it.
7. Settle-up (`Settlement`), `PeriodNet`, `LifetimeNet` and the stats
   rows use `tableChips`, so they show the real values in both modes.
8. The leaderboard (`Snapshot.Leaderboard`, `Standing.Net` and
   `Standing.BuyIns`) shows the play ledger in a friendly game: play bank
   + play stack - play chips given. So the table has a ranking for fun.
   In a real game it shows the real values, as before. The TUI reads
   `Snapshot.Settings.Friendly`; the snapshot has no other flag.
9. The log lines, one line for everyone:
   - `dhruv started a friendly game: play chips, nothing counts.
     Everyone sits again.`
   - `dhruv ended the friendly game. Real money counts again. Everyone
     sits again.`
   - The room adds "Everyone sits again." only when the change stood up
     a player.
   - A change of the mode and the stakes in one call names both:
     `dhruv started a friendly game at 10/20, buy-in 2,000 chips: play
     chips, nothing counts.` and `dhruv ended the friendly game. Real
     money counts again at 5/10, buy-in 1,000 chips (₹200).`
   - In a friendly game, the lines of a change of the stakes name chips
     only, with no money (`buyInText`): `dhruv changed the stakes to
     10/20, buy-in 2,000 chips. Everyone sits again.`
10. The host log line "table settings changed" has `friendly=true` or
    `friendly=false`.

### The TUI

- The TABLE SETTINGS box has a 4th row, `Friendly game   Off` or `On`.
  On that row, Tab, `←` and `→` turn the switch on and off (Tab does
  not go to the next row there; ↑/↓ and Shift+Tab do). Digits,
  `⌫` and Ctrl+U do nothing there. The hints of the row are `↑/↓ choose ·
  Tab on/off · Enter save` and `Esc cancel`. While the switch is on, a
  note under the row says `play chips · no money or stats count`, and
  the buy-in shows `play chips` in place of `chips = ₹200`. Enter saves
  all the fields. The 80x24 render of the "friendly: settings box,
  switch on" fixture:

  ```
  ╭─ TABLE SETTINGS ───────────────────────────╮
  │                                            │
  │   Buy-in               1,000  play chips   │
  │   Small blind              5               │
  │   Big blind               10               │
  │ ▸ Friendly game           On               │
  │     play chips · no money or stats count   │
  │                                            │
  │ ↑/↓ choose · Tab on/off · Enter save       │
  │ Esc cancel                                 │
  ╰────────────────────────────────────────────╯
  ```

- The label column is 13 cells wide now, so "Friendly game" fits. `↓`
  from the big blind goes to the switch, and `↓` on the switch wraps to
  the buy-in.
- The box checks the stakes with `CheckTableSettings` only when they
  change, as the room does.
- The header shows `FRIENDLY` before the blinds in a friendly game, in
  the bold colour of the notices: `♠ STACK OVERFLOW  FRIENDLY · Blinds
  5/10 · …`. When the title and the marker do not fit, the title goes.
  On a very narrow screen, the right part is cut to keep the marker. The
  info after the marker needs 4 cells (` · ` and the ellipsis). With
  less room, the header shows the title and the marker only, so that
  the cut never takes the end of the marker. The header never wraps.
- The profile box (`M`) names the bank row `Play bank` in a friendly
  game.
- When the host starts or ends a friendly game, an open sit picker (not
  the picker of a held seat) closes. The notice says `The host started a
  friendly game. Press S to sit with play chips.` or `The host ended the
  friendly game. Press S to sit with real money.` It does not say that
  the bank is empty, because `Me.Bank` then is the bank of the other
  mode.
- No text shows money for play chips. The places that convert chips to
  money, and what they show in a friendly game:
  - The money of the buy-in in the TABLE SETTINGS box: `play chips`.
  - The heading of the STAKES CHANGED box (`resitHeading`): `buy-in
    2,000 chips`, with no money.
  - The top-up of the sit picker and of the rebuy line (`topUpText`):
    `300 from play bank + 700 free`.
  - The server log lines (`buyInText`): chips only.
  - The stats screen and settle-up keep the real money, because they
    show the real values.
- The other play chip texts: the sit picker has `1  Buy-in  1,000 · play
  chips (free)` with an empty play bank, `1,450 stays in play bank`, and
  `2  Play bank  3,450`. The rebuy line is `Buy back in for 1,000 from
  play bank` or `Buy back in for 1,000 play chips (free)`. The status
  line of a watcher says `play bank 3,450` or `free play chips: 1,000`.
  The header says `play bank`. The leaderboard heads the net column
  `Play net`. The pot odds are chip ratios, so they do not change. The
  screenshot links draw the TUI frame, so they follow these rules.
- The picker for a held seat (`resitTitleOf`): when the new settings are
  friendly, the title is `FRIENDLY GAME` and a last line says
  `Friendly game: play chips, nothing counts.` When the change ended a
  friendly game (`ResitNotice.EndedFriendly`), the title is `REAL MONEY`
  and a last line says `Real money counts again.` Else the title stays
  `STAKES CHANGED`. It is still one picker.
- The stats screen (the Stats, Fun and Host tabs) shows `Friendly game
  on: these hands do not count.` above the legend in a friendly game.
- The help has no new key. The `D / U` row of the admin help has no
  free space at 80x24, so it does not name the friendly game.
- Preview fixtures (preview_batch18.go): "friendly: settings box, switch
  on", "friendly: settings box in a friendly game", "friendly: header",
  "friendly: busted, top-up", "friendly: sit picker", "friendly: sit
  picker, small play bank", "friendly: stakes changed box, on",
  "friendly: stakes changed box, off" and "friendly: stats".

### Contract (additions to the api.go files)

- server/api.go:
  - `TableSettings.Friendly bool`.
  - `ResitNotice.EndedFriendly bool`: a change after the stand-up of the
    player ended a friendly game. It stays true for a next change in the
    real game, until the player sits. A new friendly game clears it.
  - `Session.SitWithMode(seat, c, friendly)` and `ErrModeChanged`: a
    sit that the room refuses when the live mode is not the mode that
    the client showed.
  - Doc comments: `Me.Bank` is the play bank in a friendly game;
    `Standing.Net` and `Standing.BuyIns` come from the play ledger in a
    friendly game; `SetTableSettings` names the friendly game rules.
- engine/api.go and tui/api.go: no change. The `session` interface of
  the TUI has `SitWithMode` in place of `SitWith`.

### Batch 18 build notes

- The server code is in internal/server/friendly.go. The changes to the
  existing paths are small: `handleSit`, `handleRebuy` and `standUp` use
  `Room.book`; `bankOf` reads the live ledger; `tableChips` returns no
  chips in a friendly game; `endHand` and `accrueSeated` skip a friendly
  game; `leaderboard` reads the play ledger.
- Tests: internal/server/batch18_test.go has a test for each rule: the
  admin rule, the hand rule, the stand-up with held seats, the real
  ledger after a friendly sit, rebuy and top-up, the play bank after a
  stand-up, the end of the play ledgers, a full friendly hand that
  changes no field of an account (the JSON of each account before and
  after), the state file after a friendly hand, a crash during a friendly
  hand (`TestFriendlyCrashKeepsRealBanks`), settle-up and the stats rows,
  the leaderboard, a restart, the log lines, `LinkPIN`, the same values,
  a change of the mode and the stakes in one call, and `MarkSettled`.
  A break of the main rules (the stats, the seated time, the state
  file) made the tests fail.
- `TestCardStability` (cardstab_test.go) has a friendly game op. While a
  friendly game runs, the sums of the real banks, of the real
  `BoughtChips`, of the buy-in counts and of the hand counts stay the
  same, and the state file holds the real banks only. A sit that took
  the real ledger made the test fail.
- internal/tui/batch18_test.go tests the switch row, the save with
  `Friendly`, the check of only changed stakes, the header marker at
  each width, the texts with no money, the STAKES CHANGED box for on and
  off, the stats line, the fit at 80x24 and wider, the mode of each sit,
  the picker notice after a change of the mode and the `Play bank` row
  of the profile box. `TestFriendlySitWithModeRefusesOtherMode` (server)
  tests the refused sit in both directions. One test of batch
  17 (`TestSettingsTyping`) now moves over the 4th row.
