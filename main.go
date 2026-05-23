package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type Profile struct {
	DSN    string `json:"dsn"`
	Tunnel string `json:"tunnel"`
}

type Config struct {
	Profiles map[string]Profile `json:"profiles"`
}

func main() {
	dsn := flag.String("dsn", "", "PostgreSQL connection string")
	tunnel := flag.String("tunnel", "", "SSH tunnel spec: localPort:remoteHost:remotePort sshHost")
	profile := flag.String("profile", "", "Profile name from ~/.config/pgq/profiles.json")
	format := flag.String("format", "table", "Output format: table, csv, json")
	timeout := flag.Duration("timeout", 30*time.Second, "Query timeout")
	portConflict := flag.String("if-port-used", "fail", "Action when tunnel port is occupied: fail, kill, reuse")
	listProfiles := flag.Bool("profiles", false, "List available profiles")
	flag.Parse()

	cfg := loadConfig()

	if *listProfiles {
		if cfg == nil || len(cfg.Profiles) == 0 {
			fmt.Println("No profiles configured. Add them to ~/.config/pgq/profiles.json")
			return
		}
		for name, p := range cfg.Profiles {
			tunnelInfo := "(no tunnel)"
			if p.Tunnel != "" {
				tunnelInfo = p.Tunnel
			}
			fmt.Printf("  %-20s tunnel: %s\n", name, tunnelInfo)
		}
		return
	}

	// Resolve profile
	if *profile != "" {
		if cfg == nil {
			fmt.Fprintln(os.Stderr, "error: no profiles.json found")
			os.Exit(1)
		}
		p, ok := cfg.Profiles[*profile]
		if !ok {
			fmt.Fprintf(os.Stderr, "error: profile %q not found. Available: %s\n", *profile, profileNames(cfg))
			os.Exit(1)
		}
		if *dsn == "" {
			*dsn = p.DSN
		}
		if *tunnel == "" {
			*tunnel = p.Tunnel
		}
	}

	if *dsn == "" {
		fmt.Fprintln(os.Stderr, "error: --dsn or --profile is required")
		flag.Usage()
		os.Exit(1)
	}

	query := strings.Join(flag.Args(), " ")
	if query == "" {
		fmt.Fprintln(os.Stderr, "error: SQL query required as positional argument")
		flag.Usage()
		os.Exit(1)
	}

	// Start SSH tunnel if specified
	var sshCmd *exec.Cmd
	if *tunnel != "" {
		var err error
		sshCmd, err = startTunnel(*tunnel, *portConflict)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error starting SSH tunnel: %v\n", err)
			os.Exit(1)
		}
		defer func() {
			if sshCmd != nil && sshCmd.Process != nil {
				sshCmd.Process.Kill()
			}
		}()
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	conn, err := pgx.Connect(ctx, *dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error connecting to database: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	rows, err := conn.Query(ctx, query)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error executing query: %v\n", err)
		os.Exit(1)
	}
	defer rows.Close()

	switch *format {
	case "csv":
		printCSV(rows)
	case "json":
		printJSON(rows)
	default:
		printTable(rows)
	}
}

func loadConfig() *Config {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	path := filepath.Join(home, ".config", "pgq", "profiles.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil
	}
	return &cfg
}

func profileNames(cfg *Config) string {
	names := make([]string, 0, len(cfg.Profiles))
	for k := range cfg.Profiles {
		names = append(names, k)
	}
	return strings.Join(names, ", ")
}

func startTunnel(spec string, portConflict string) (*exec.Cmd, error) {
	parts := strings.Fields(spec)
	if len(parts) < 2 {
		return nil, fmt.Errorf("invalid tunnel spec, expected: \"localPort:remoteHost:remotePort sshHost [ssh_flags...]\"")
	}

	localForward := parts[0]
	sshHost := parts[1]
	localPort := strings.SplitN(localForward, ":", 2)[0]

	if isPortOpen(localPort) {
		switch portConflict {
		case "reuse":
			return nil, nil
		case "kill":
			killProcessOnPort(localPort)
		default:
			return nil, fmt.Errorf("port %s is already in use (use --if-port-used=kill or --if-port-used=reuse)", localPort)
		}
	}

	var sshArgs []string
	if runtime.GOOS == "windows" {
		sshArgs = []string{"-N", "-L", localForward, sshHost}
	} else {
		sshArgs = []string{"-N", "-o", "StrictHostKeyChecking=accept-new", "-L", localForward, sshHost}
	}
	sshArgs = append(sshArgs, parts[2:]...)

	cmd := exec.Command("ssh", sshArgs...)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("ssh start failed: %w", err)
	}

	// Wait for the tunnel to be ready
	if err := waitForPort(localPort, 10*time.Second); err != nil {
		cmd.Process.Kill()
		return nil, fmt.Errorf("tunnel did not become ready: %w", err)
	}

	return cmd, nil
}

func killProcessOnPort(port string) {
	if runtime.GOOS == "windows" {
		// netstat -ano | findstr :PORT -> get PID -> taskkill
		out, err := exec.Command("cmd", "/c", fmt.Sprintf("netstat -ano | findstr LISTENING | findstr :%s", port)).Output()
		if err != nil || len(out) == 0 {
			return
		}
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 5 {
				continue
			}
			pid := fields[len(fields)-1]
			if pid != "0" {
				exec.Command("taskkill", "/F", "/PID", pid).Run()
			}
		}
	} else {
		// lsof -ti :PORT | xargs kill
		out, err := exec.Command("lsof", "-ti", ":"+port).Output()
		if err != nil || len(out) == 0 {
			return
		}
		for _, pid := range strings.Fields(strings.TrimSpace(string(out))) {
			exec.Command("kill", pid).Run()
		}
	}
	// Give OS time to release the port
	time.Sleep(300 * time.Millisecond)
}

func isPortOpen(port string) bool {
	conn, err := net.DialTimeout("tcp", "localhost:"+port, 500*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func waitForPort(port string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", "localhost:"+port, 500*time.Millisecond)
		if err == nil {
			conn.Close()
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("port %s not reachable after %v", port, timeout)
}

func printTable(rows pgx.Rows) {
	fields := rows.FieldDescriptions()
	headers := make([]string, len(fields))
	for i, f := range fields {
		headers[i] = string(f.Name)
	}

	var allRows [][]string
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error reading row: %v\n", err)
			return
		}
		row := make([]string, len(values))
		for i, v := range values {
			if v == nil {
				row[i] = "NULL"
			} else {
				row[i] = fmt.Sprintf("%v", v)
			}
		}
		allRows = append(allRows, row)
	}

	if err := rows.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return
	}

	// Calculate column widths
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = len(h)
	}
	for _, row := range allRows {
		for i, cell := range row {
			if len(cell) > widths[i] {
				widths[i] = len(cell)
			}
		}
	}

	// Cap max width
	for i := range widths {
		if widths[i] > 80 {
			widths[i] = 80
		}
	}

	printRow(os.Stdout, headers, widths)
	printSeparator(os.Stdout, widths)
	for _, row := range allRows {
		printRow(os.Stdout, row, widths)
	}

	fmt.Fprintf(os.Stderr, "\n(%d rows)\n", len(allRows))
}

func printRow(w io.Writer, cells []string, widths []int) {
	for i, cell := range cells {
		if i > 0 {
			fmt.Fprint(w, " | ")
		}
		if len(cell) > widths[i] {
			cell = cell[:widths[i]-3] + "..."
		}
		fmt.Fprintf(w, "%-*s", widths[i], cell)
	}
	fmt.Fprintln(w)
}

func printSeparator(w io.Writer, widths []int) {
	for i, width := range widths {
		if i > 0 {
			fmt.Fprint(w, "-+-")
		}
		fmt.Fprint(w, strings.Repeat("-", width))
	}
	fmt.Fprintln(w)
}

func printCSV(rows pgx.Rows) {
	writer := csv.NewWriter(os.Stdout)
	defer writer.Flush()

	fields := rows.FieldDescriptions()
	headers := make([]string, len(fields))
	for i, f := range fields {
		headers[i] = string(f.Name)
	}
	writer.Write(headers)

	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error reading row: %v\n", err)
			return
		}
		row := make([]string, len(values))
		for i, v := range values {
			if v == nil {
				row[i] = ""
			} else {
				row[i] = fmt.Sprintf("%v", v)
			}
		}
		writer.Write(row)
	}
}

func printJSON(rows pgx.Rows) {
	fields := rows.FieldDescriptions()
	headers := make([]string, len(fields))
	for i, f := range fields {
		headers[i] = string(f.Name)
	}

	var results []map[string]any
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error reading row: %v\n", err)
			return
		}
		obj := make(map[string]any, len(values))
		for i, v := range values {
			obj[headers[i]] = v
		}
		results = append(results, obj)
	}

	if err := rows.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.Encode(results)
}
