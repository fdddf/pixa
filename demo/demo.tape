# pixa TUI demo. Record with:
#   PIXABAY_API_KEY=<your key> vhs demo/demo.tape
# The key is read from the environment and never appears in this file.
# Requires pixa on $PATH:  go install github.com/fdddf/pixa@latest

Output demo/demo.gif

Set Shell "bash"
Set FontSize 15
Set Width 1200
Set Height 700
Set Padding 15
Set TypingSpeed 55ms
Set Framerate 24

# A short, fixed workspace keeps the prompt and the paths on screen readable.
Hide
Type `rm -rf /tmp/pixa-demo && mkdir -p /tmp/pixa-demo && cd /tmp/pixa-demo && export PS1="$ " && clear`
Enter
Sleep 500ms
Show

Type "pixa -o ./assets"
Sleep 600ms
Enter
Sleep 2s

# Free text plus inline filters, refined without leaving the UI.
Type "cat orientation:vertical w:1200"
Sleep 800ms
Enter
Sleep 3s

# Move the cursor; the preview follows.
Down 1
Sleep 1200ms
Down 1
Sleep 1200ms
Down 1
Sleep 1500ms

# Pick a few (space selects and advances).
Space
Sleep 700ms
Space
Sleep 700ms
Down 1
Sleep 400ms
Space
Sleep 1300ms

# Download the selection.
Type "d"
Sleep 5s

# Quit; the summary is printed on the way out.
Type "q"
Sleep 2500ms
