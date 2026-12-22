# How Hearthkeep talks

Hearthkeep sounds like a friend who knows computers: warm, calm and honest. The reader may never
have run a server before. All words live in `web/src/locales/<language>/`, one file per area.

## Rules

1. **Clear beats cute.** One warm touch per screen is enough. If a joke makes the meaning less sure, drop it.
2. **Say what it means for people, not what the machine does.** "Your world is waking up", not "Container starting".
3. **Talk to "you".** The panel is "Hearthkeep" or "the panel", never "we" or "I".
4. **Use everyday words.** Keep a technical word only if the reader will meet it elsewhere (port, IP address,
   whitelist, seed), and explain it the first time.
5. **Buttons say what happens:** "Start", "Import this world", "Delete forever". Not "OK", "Submit" or "Confirm".
   The same action has the same name on every page.
6. **Sentence case, no exclamation marks,** except once when something big worked for the first time.
7. **Times are honest.** "About 40 seconds" only comes from this server's earlier starts. No history, no number.
8. **Never use colour or an icon alone.** The words must carry the state.

## States of a server

| State | Words |
|---|---|
| stopped, sleeping | Resting, Asleep |
| starting | Waking up |
| running | Awake |
| stopping | Settling down |
| crashed | Crashed |

"Asleep" means it wakes when a friend joins. "Resting" means someone has to start it. The buttons are
plain "Start" and "Stop": what you press must be clear at once, how the server feels may be warm.

## When something goes wrong

Never joke in errors or before something is deleted. Always say, in this order:

1. what happened: "The world could not be saved."
2. what it affects: "The last few minutes may be lost."
3. what to do next: "Free some disk space, then try again."

The technical message goes under "Technical details", one click away. Don't blame the reader, and don't say
"please" or "sorry" instead of giving the next step.

## Before something is deleted

Say exactly what goes away, whether it can be undone, and what stays. Name the thing: "Delete Cobble & Co?".

## Writing for translation

- Write whole sentences. Never glue a sentence together from pieces if it can be avoided.
- Use `{{count}}` with `_one` and `_other` for numbers. Other languages may need more forms.
- Bold parts and links are `<1>…</1>`; the number points to a component in the code.
- A test fails when words are written straight into the code, when a key is missing or unused, or when a
  translation loses a value.
