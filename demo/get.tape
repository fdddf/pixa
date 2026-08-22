# pixa non-interactive demo. Record with:
#   PIXABAY_API_KEY=<your key> vhs demo/get.tape
# The key is read from the environment and never appears in this file.

Output demo/get.gif

Set Shell "bash"
Set FontSize 15
Set Width 1200
Set Height 620
Set Padding 15
Set TypingSpeed 45ms
Set Framerate 24

Hide
Type `rm -rf /tmp/pixa-get && mkdir -p /tmp/pixa-get && cd /tmp/pixa-get && export PS1="$ " && clear`
Enter
Sleep 500ms
Show

# Scripted download: filters as flags.
Type "pixa get sunset --count 4 --min-width 1920 --orientation horizontal -o ./assets"
Sleep 700ms
Enter
Sleep 7s

# Run it again — everything is already there, so nothing is refetched.
Type "pixa get sunset --count 4 --min-width 1920 --orientation horizontal -o ./assets"
Sleep 600ms
Enter
Sleep 4s

# Attribution comes straight out of the manifest.
Type "pixa credits ./assets | head -8"
Sleep 500ms
Enter
Sleep 4s
