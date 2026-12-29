export const installCommands = {
  script: "curl -sSf https://install.portr.dev | sh",
  homebrew: "brew install amalshaji/taps/portr",
}

export const tunnelCommand = "portr http 3000"

// The client goes to this server when no other one is named.
const defaultServer = "app.portr.dev"

export const loginCommand = (host: string) =>
  host === defaultServer
    ? "portr auth login"
    : `portr auth login --remote ${host}`
