package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const liveKey = "live.b.c:id"

// fakeValkey speaks just enough of the Valkey protocol for SET, GET, DEL and DBSIZE. Only liveKey exists.
type fakeValkey struct {
	listener net.Listener
	mu       sync.Mutex
	commands [][]string
}

func newFakeValkey(t *testing.T) *fakeValkey {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &fakeValkey{listener: listener}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go server.serve(connection)
		}
	}()
	return server
}

func (s *fakeValkey) serve(connection net.Conn) {
	defer connection.Close()
	reader := bufio.NewReader(connection)
	for {
		command, err := readCommand(reader)
		if err != nil || len(command) == 0 {
			return
		}
		reply := "-ERR unknown command\r\n" // The client falls back when HELLO is unknown.
		switch strings.ToUpper(command[0]) {
		case "SET":
			reply = "+OK\r\n"
		case "DBSIZE":
			reply = ":3\r\n"
		case "DEL":
			reply = ":0\r\n"
			if len(command) == 2 && command[1] == liveKey {
				reply = ":1\r\n"
			}
		case "GET":
			reply = "$-1\r\n"
			if len(command) == 2 && command[1] == liveKey {
				reply = "$1\r\n7\r\n"
			}
		}
		s.mu.Lock()
		s.commands = append(s.commands, command)
		s.mu.Unlock()
		if _, err := io.WriteString(connection, reply); err != nil {
			return
		}
	}
}

// readCommand reads an array of bulk strings, the form in which clients send commands.
func readCommand(reader *bufio.Reader) ([]string, error) {
	count, err := readLength(reader, "*")
	if err != nil {
		return nil, err
	}
	command := make([]string, 0, count)
	for range count {
		length, err := readLength(reader, "$")
		if err != nil {
			return nil, err
		}
		data := make([]byte, length+2) // With the closing CRLF.
		if _, err := io.ReadFull(reader, data); err != nil {
			return nil, err
		}
		command = append(command, string(data[:length]))
	}
	return command, nil
}

func readLength(reader *bufio.Reader, prefix string) (int, error) {
	line, err := reader.ReadString('\n')
	if err != nil {
		return 0, err
	}
	digits, ok := strings.CutPrefix(strings.TrimSpace(line), prefix)
	if !ok {
		return 0, errors.New("unexpected line " + strconv.Quote(line))
	}
	return strconv.Atoi(digits)
}

// dataCommands returns what was sent apart from the connection setup.
func (s *fakeValkey) dataCommands() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var commands [][]string
	for _, command := range s.commands {
		if name := strings.ToUpper(command[0]); name != "HELLO" && name != "CLIENT" {
			commands = append(commands, command)
		}
	}
	return commands
}

func (s *fakeValkey) store(t *testing.T) *valkeyStore {
	t.Helper()
	store := newValkeyStore("127.0.0.1", s.listener.Addr().(*net.TCPAddr).Port)
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func shortContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// TC1
func TestTokenKey(t *testing.T) {
	if got, want := tokenKey("a.b.c"), "a.b.c:id"; got != want {
		t.Errorf("key = %q, want %q", got, want)
	}
}

// TC23
func TestValkeyStoreSaveToken(t *testing.T) {
	for _, test := range []struct {
		name   string
		expire time.Duration
		want   []string
	}{
		{"with expiry", time.Hour, []string{"set", "a.b.c:id", "7", "ex", "3600"}},
		{"without expiry", 0, []string{"set", "a.b.c:id", "7"}}, // TC21
	} {
		t.Run(test.name, func(t *testing.T) {
			server := newFakeValkey(t)
			if err := server.store(t).SaveToken(shortContext(t), "a.b.c", "7", test.expire); err != nil {
				t.Fatal(err)
			}
			commands := server.dataCommands()
			if len(commands) != 1 {
				t.Fatalf("commands = %q, want one SET", commands)
			}
			if !slices.EqualFunc(commands[0], test.want, strings.EqualFold) {
				t.Errorf("command = %q, want %q", commands[0], test.want)
			}
		})
	}
}

// TC23
func TestValkeyStoreFindToken(t *testing.T) {
	userID, err := newFakeValkey(t).store(t).FindToken(shortContext(t), "live.b.c")
	if err != nil {
		t.Fatal(err)
	}
	if userID != "7" {
		t.Errorf("user id = %q, want 7", userID)
	}
}

// TC23
func TestValkeyStoreFindTokenAbsent(t *testing.T) {
	server := newFakeValkey(t)
	if _, err := server.store(t).FindToken(shortContext(t), "a.b.c"); !errors.Is(err, errTokenNotFound) {
		t.Errorf("error = %v, want %v", err, errTokenNotFound)
	}
	commands := server.dataCommands()
	if len(commands) != 1 || !slices.EqualFunc(commands[0], []string{"get", "a.b.c:id"}, strings.EqualFold) {
		t.Errorf("commands = %q, want one GET of a.b.c:id", commands)
	}
}

// TC86
func TestValkeyStoreDeleteToken(t *testing.T) {
	for name, token := range map[string]string{"deleted": "live.b.c", "absent": "a.b.c"} {
		t.Run(name, func(t *testing.T) {
			server := newFakeValkey(t)
			if err := server.store(t).DeleteToken(shortContext(t), token); err != nil {
				t.Error(err)
			}
			commands := server.dataCommands()
			if len(commands) != 1 || !slices.EqualFunc(commands[0], []string{"del", token + ":id"}, strings.EqualFold) {
				t.Errorf("commands = %q, want one DEL of %s:id", commands, token)
			}
		})
	}
}

// TC23
func TestValkeyStoreUnreachable(t *testing.T) {
	server := newFakeValkey(t)
	if err := server.listener.Close(); err != nil {
		t.Fatal(err)
	}
	store := server.store(t)
	if _, err := store.FindToken(shortContext(t), "a.b.c"); err == nil || errors.Is(err, errTokenNotFound) {
		t.Errorf("FindToken error = %v, want a connection error", err)
	}
	if err := store.SaveToken(shortContext(t), "a.b.c", "7", time.Hour); err == nil {
		t.Error("SaveToken reported success")
	}
	if err := store.DeleteToken(shortContext(t), "a.b.c"); err == nil {
		t.Error("DeleteToken reported success")
	}
}
