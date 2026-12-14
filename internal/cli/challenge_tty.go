package cli

import (
	"bufio"
	"fmt"
	"os"

	"github.com/achrafthegeek/open-turkey-gui/internal/lock"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

// promptChallenge shows the challenge in the terminal and reads what the user
// types. (Verification itself happens in lock.Verify, called by core.)
func promptChallenge(challenge string) (string, error) {
	fmt.Println()
	fmt.Println("=== UNLOCK CHALLENGE ===")
	fmt.Println()
	fmt.Printf("To unlock, type EXACTLY the text below (%d characters):\n", len(challenge))
	fmt.Println()
	fmt.Println(lock.FormatChallenge(challenge, 70))
	fmt.Println()
	fmt.Print("Type the text above: ")

	// bufio.Scanner reads the whole line (fmt.Scan would stop at the first
	// space). The buffer is enlarged to fit long challenges.
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return "", fmt.Errorf("reading input: %w", err)
		}
		return "", fmt.Errorf("empty input: no text was typed")
	}
	return scanner.Text(), nil
}

// printUnlockFailure explains where the typed text diverged from the challenge.
func printUnlockFailure(r model.UnlockResult) {
	fmt.Println()
	fmt.Println("Incorrect text! Unlock denied.")
	switch {
	case r.Position > 0:
		fmt.Printf("Mismatch at position %d: expected '%s', got '%s'\n", r.Position, r.Expected, r.Got)
	case r.TypedLen < r.RequiredLen:
		fmt.Printf("Text too short! You typed %d characters, but %d are required.\n", r.TypedLen, r.RequiredLen)
	default:
		fmt.Printf("Text too long! You typed %d characters, but %d are required.\n", r.TypedLen, r.RequiredLen)
	}
}
