package sdk

import (
	"context"
	"errors"
	"sync"

	"github.com/hashicorp/go-plugin"
	"github.com/mozership/probe/internal/pb"
	"google.golang.org/grpc"
)

// Question is what an action asks the person running the workflow, such as
// the one-time code a server asks for to log in.
type Question struct {
	Text string
	// Echo is whether the answer is shown as it is typed; false for a
	// secret.
	Echo bool
}

// Prompter asks the person running the workflow what only they can answer,
// at the terminal they run it from.
type Prompter interface {
	Prompt(ctx context.Context, q Question) (string, error)
}

// ErrNoPrompter is returned by an action that needs an answer from the
// person running the workflow when Call.Prompter is nil.
var ErrNoPrompter = errors.New("no one is at a terminal to answer: run probe from one, with standard input a terminal")

// promptServer answers the Ask of an action with the Prompter of the runner.
type promptServer struct {
	p Prompter
}

func (s *promptServer) Ask(ctx context.Context, q *pb.Question) (*pb.Answer, error) {
	text, err := s.p.Prompt(ctx, Question{Text: q.GetText(), Echo: q.GetEcho()})
	if err != nil {
		return nil, err
	}
	return &pb.Answer{Text: text}, nil
}

// callPrompter gives up on a question once the call it is asked for is
// over, as the action may ask with a context that never ends.
type callPrompter struct {
	ctx context.Context
	p   Prompter
}

func (c callPrompter) Prompt(ctx context.Context, q Question) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(c.ctx, cancel)()
	return c.p.Prompt(ctx, q)
}

// servePrompter serves p through broker for the action of one call, and
// returns the id the action dials it by.
func servePrompter(broker *plugin.GRPCBroker, p Prompter) uint32 {
	id := broker.NextId()
	go broker.AcceptAndServe(id, func(opts []grpc.ServerOption) *grpc.Server {
		s := grpc.NewServer(opts...)
		pb.RegisterPrompterServer(s, &promptServer{p: p})
		return s
	})
	return id
}

// brokerPrompter is the Prompter of the runner, as an action reaches it. It
// connects on the first question, as most calls ask none.
type brokerPrompter struct {
	broker *plugin.GRPCBroker
	id     uint32

	mu     sync.Mutex
	conn   *grpc.ClientConn
	client pb.PrompterClient
}

func (b *brokerPrompter) Prompt(ctx context.Context, q Question) (string, error) {
	client, err := b.dial()
	if err != nil {
		return "", err
	}
	a, err := client.Ask(ctx, &pb.Question{Text: q.Text, Echo: q.Echo})
	if err != nil {
		return "", fromRPC(err)
	}
	return a.GetText(), nil
}

func (b *brokerPrompter) dial() (pb.PrompterClient, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.client == nil {
		conn, err := b.broker.Dial(b.id)
		if err != nil {
			return nil, err
		}
		b.conn = conn
		b.client = pb.NewPrompterClient(conn)
	}
	return b.client, nil
}

func (b *brokerPrompter) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn != nil {
		_ = b.conn.Close()
	}
}
