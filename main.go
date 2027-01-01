// garmin-personal-mcp-port: a Go port of @indaco/garmin-personal-mcp, a read-only stdio MCP server
// for the official Garmin Connect Personal API. See README.md and LICENSE.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// serverName and serverVersion are what the original reports to the client.
const (
	serverName    = "garmin-personal"
	serverVersion = "0.20.0"
	// portVersion counts the releases of the port for one upstream version.
	portVersion = serverVersion + "-go.2"
)

func newServer(config Config) *mcp.Server {
	// no "logging" capability: the original has none
	server := mcp.NewServer(&mcp.Implementation{Name: serverName, Version: serverVersion},
		&mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{}})
	registerTools(server, newGarminTools(newGarminAPIClient(config), config.DataDir))
	registerPrompts(server)
	return server
}

func main() {
	// new files are private, and no core dump can hold the key
	syscall.Umask(0o077)
	_ = syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{})

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--version":
			fmt.Println("garmin-personal-mcp-port " + portVersion)
			return
		default:
			// stdout is the MCP channel: nothing else is written to it
			fmt.Fprintf(os.Stderr, "garmin-personal-mcp-port: unknown argument %q. The port has the MCP server only (no argument) and --version; the original's setup, doctor, info, refresh, schedule and year-card commands are not ported.\n", os.Args[1])
			os.Exit(2)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// stdio transport only: the server opens no listening socket
	if err := newServer(loadConfig(os.Getenv)).Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "garmin-personal-mcp-port:", err)
		os.Exit(1)
	}
}
