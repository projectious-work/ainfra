package editor

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	maximumMessage = 16 << 20
	maximumHeader  = 8 << 10
)

// JSON-RPC and LSP error codes.
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeUnknownMethod  = -32601
	codeInvalidParams  = -32602
	codeNotInitialized = -32002
)

type message struct {
	ID     *json.RawMessage `json:"id"`
	Method string           `json:"method"`
	Params json.RawMessage  `json:"params"`
}

type responseError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// readMessage returns the body of the next message. io.EOF means that the
// input ended between two messages.
func readMessage(reader *bufio.Reader) ([]byte, error) {
	length, read := -1, 0
	for {
		line, err := reader.ReadSlice('\n')
		read += len(line)
		if err != nil {
			if errors.Is(err, io.EOF) && read == 0 {
				return nil, io.EOF
			}
			return nil, errors.New("a message header is incomplete")
		}
		if read > maximumHeader {
			return nil, errors.New("a message header is too long")
		}
		text := strings.TrimRight(string(line), "\r\n")
		if text == "" {
			break
		}
		name, value, found := strings.Cut(text, ":")
		if !found {
			return nil, errors.New("a message header is invalid")
		}
		if strings.EqualFold(name, "Content-Length") {
			length, err = strconv.Atoi(strings.TrimSpace(value))
			if err != nil || length < 0 {
				return nil, errors.New("the length of a message is invalid")
			}
		}
	}
	if length < 0 {
		return nil, errors.New("the length of a message is missing")
	}
	if length > maximumMessage {
		return nil, fmt.Errorf("a message is longer than %d bytes", maximumMessage)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(reader, body); err != nil {
		return nil, errors.New("a message is incomplete")
	}
	return body, nil
}

func writeMessage(writer io.Writer, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode a message: %w", err)
	}
	if _, err := fmt.Fprintf(writer, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
		return fmt.Errorf("write a message: %w", err)
	}
	return nil
}
