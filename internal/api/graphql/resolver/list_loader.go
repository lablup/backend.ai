package resolver

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/vikstrous/dataloadgen"
)

// listKey is one to-many field under a parent: the parent and the name of the arguments of
// the field. Fields with the same arguments share a batch; fields with other arguments have
// another Args and are read on their own.
type listKey[P comparable] struct {
	Parent P
	// Args is the text that names the arguments (argsName).
	Args string
}

// listPages is what a listRead read: the page of each parent, and the error of each parent
// that failed. A parent in neither map gets the zero page.
type listPages[P comparable, Pg any] struct {
	Pages  map[P]Pg
	Failed map[P]error
}

// listRead reads the page of each parent of one argument set, with one store call
// (ReadNested or ReadScopeEach). An error it returns is the error of every parent.
type listRead[P comparable, A, Pg any] func(ctx context.Context, parents []P, args A) (listPages[P, Pg], error)

// listLoader loads the page of a to-many field under a parent, keyed by the parent and the
// arguments of the field. The loader of a request batches the fields it sees within a wait:
// the keys of one argument set are read together, one page for each parent.
type listLoader[P comparable, A, Pg any] struct {
	loader *dataloadgen.Loader[listKey[P], Pg]
	// args holds the arguments of each name the request used, for the batch function.
	mu   sync.Mutex
	args map[string]A
}

// newListLoader returns a loader that reads each group of keys with read.
func newListLoader[P comparable, A, Pg any](read listRead[P, A, Pg], opts ...dataloadgen.Option) *listLoader[P, A, Pg] {
	l := &listLoader[P, A, Pg]{args: map[string]A{}}
	l.loader = dataloadgen.NewLoader(func(ctx context.Context, keys []listKey[P]) ([]Pg, []error) {
		return l.batch(ctx, read, keys)
	}, opts...)
	return l
}

// batch groups the keys by their arguments and reads each group with one read.
func (l *listLoader[P, A, Pg]) batch(ctx context.Context, read listRead[P, A, Pg], keys []listKey[P]) ([]Pg, []error) {
	out := make([]Pg, len(keys))
	errs := make([]error, len(keys))
	groups := map[string][]int{}
	var order []string
	for i, k := range keys {
		if _, ok := groups[k.Args]; !ok {
			order = append(order, k.Args)
		}
		groups[k.Args] = append(groups[k.Args], i)
	}
	for _, name := range order {
		idx := groups[name]
		parents := make([]P, len(idx))
		for j, i := range idx {
			parents[j] = keys[i].Parent
		}
		res, err := read(ctx, parents, l.argsOf(name))
		for _, i := range idx {
			switch ferr, bad := res.Failed[keys[i].Parent]; {
			case err != nil:
				errs[i] = err
			case bad:
				errs[i] = ferr
			default:
				out[i] = res.Pages[keys[i].Parent]
			}
		}
	}
	return out, errs
}

func (l *listLoader[P, A, Pg]) argsOf(name string) A {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.args[name]
}

// load returns the page under the parent for the arguments named name. The same name must
// come with the same args.
func (l *listLoader[P, A, Pg]) load(ctx context.Context, parent P, name string, args A) (Pg, error) {
	l.remember(name, args)
	return l.loader.Load(ctx, listKey[P]{Parent: parent, Args: name})
}

func (l *listLoader[P, A, Pg]) remember(name string, args A) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.args[name] = args
}

// argsName is the text that tells two argument sets apart: the arguments as the client sent
// them and what the request selects from the page.
func argsName(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}
