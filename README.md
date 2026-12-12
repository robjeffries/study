# Study

Self-study tools for the math and science behind electrical and robotics engineering.

## Formula flip cards

`index.html` is a single, self-contained page. Open it in any browser and it works offline, with no install or account.

- **88 formulas** in nine decks: algebra, trigonometry, calculus, series, differential equations, linear algebra, probability, number theory, and circuits & physics. Every formula is typeset with KaTeX, which is bundled into the file.
- **Spaced repetition:** flip a card, rate it Again, Hard or Got it, and weaker cards come back sooner. Each card moves through levels 0 to 5.
- **Reference card for every formula:** what it's for, what each symbol means, a worked example with real numbers, and the common pitfall.
- **Topic pages** from the EE & robotics study map: what each topic builds on and leads to, its formulas, and a drill for just that topic.
- **Reverse mode, custom cards and a reference sheet.**

Keyboard: `Space` flip · `1` again · `2` hard · `3` got it · `S` skip · `R` reference card · `Esc` close.

Progress and custom cards are saved in your browser's local storage, so they stay on the device and browser you use.

## Adding formulas

The cards live in two plain-text blocks near the bottom of `index.html`:

- `<script type="text/plain" id="data">` holds the cards, one per line: `Name @@ LaTeX @@ note`. A line starting with `# ` begins a new deck.
- `<script type="text/plain" id="refdata">` holds the reference cards. Each starts with `@ Name` (matching a card), followed by `use:`, `sym: latex :: meaning`, `ex:` (text, with `$…$` for inline math), `eq:` (a displayed equation) and `pit:` lines.
