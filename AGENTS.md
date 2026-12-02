# Privileged commands

- Never run `sudo` or start password/fingerprint authentication prompts.
- The user runs privileged host commands manually in a dedicated terminal.
  Provide the exact command and its purpose, then wait for the user to confirm
  completion before continuing work that depends on it.
- SD-card flashing is manual: provide `sudo dd` instructions for the device
  selected by the user, and never execute the flash command.

# Writing

Use ASD-STE100 Simplified Technical English in documentation, code comments,
command messages, and commit or release text. Keep code identifiers, commands,
URLs, and quoted license text exact.
