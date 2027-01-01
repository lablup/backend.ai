package main

import (
	"errors"
	"fmt"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// reason is why a package registers the whole schema.
type reason string

const (
	outsideStore        reason = "the package is outside internal/store"
	readsCatalog        reason = "the code reads the catalog"
	readsFile           reason = "the code reads a file, which may hold SQL"
	buildsName          reason = "the code builds the name of a relation"
	relationWithoutHash reason = "a relation has no hash of its own"
	undecidedFunction   reason = "a DB function reads tables that cannot be decided"
	noTable             reason = "no table was found"
)

// cause is a reason and the code that gives it.
type cause struct {
	reason reason
	text   string // the reason, with the relation or the function it is about
	at     token.Position
}

const allowFile = "tools/dbuses/allow.go"

// wholeSchemaPackages is the packages allowed to register the whole schema, by directory, with
// every reason of each.
func wholeSchemaPackages() map[string][]reason {
	return map[string][]reason{
		"internal/dbtest":                                      {outsideStore, readsCatalog, readsFile},
		"internal/dbtest/migrationtest":                        {outsideStore, readsFile, buildsName},
		"internal/dbtest/seed":                                 {outsideStore},
		"internal/example":                                     {outsideStore},
		"internal/store/api/agent":                             {buildsName},
		"internal/store/api/authprovider":                      {readsFile},
		"internal/store/api/chatconnection":                    {readsFile},
		"internal/store/api/containerregistrynamespace":        {readsFile},
		"internal/store/api/credential":                        {readsFile},
		"internal/store/api/datasource":                        {readsFile},
		"internal/store/api/deployment":                        {buildsName},
		"internal/store/api/devicemodel":                       {readsCatalog, buildsName},
		"internal/store/api/entityshare":                       {readsFile},
		"internal/store/api/idlechecker":                       {buildsName},
		"internal/store/api/ingressaccesstoken":                {buildsName},
		"internal/store/api/ingressfrontend":                   {buildsName},
		"internal/store/api/kernel":                            {buildsName},
		"internal/store/api/kernelgroup":                       {buildsName},
		"internal/store/api/login":                             {readsFile},
		"internal/store/api/notificationchannel":               {readsFile},
		"internal/store/api/recipe":                            {buildsName},
		"internal/store/api/resourceallocation":                {buildsName},
		"internal/store/api/resourcegroup":                     {buildsName},
		"internal/store/api/role":                              {buildsName},
		"internal/store/api/rolepreset":                        {buildsName},
		"internal/store/api/runtimevariant":                    {readsCatalog, buildsName},
		"internal/store/api/secretreencrypt":                   {readsFile, buildsName},
		"internal/store/api/session":                           {buildsName},
		"internal/store/api/sessiontemplate":                   {buildsName},
		"internal/store/api/storagevolume":                     {buildsName},
		"internal/store/api/usagebucket":                       {buildsName},
		"internal/store/api/user":                              {buildsName},
		"internal/store/api/useridentity":                      {readsFile},
		"internal/store/api/vfolder":                           {buildsName},
		"internal/store/common/db":                             {buildsName},
		"internal/store/common/devicecount":                    {readsFile},
		"internal/store/common/graph":                          {buildsName},
		"internal/store/common/ingressclaim":                   {readsFile, buildsName},
		"internal/store/common/row":                            {buildsName},
		"internal/store/common/sql":                            {readsFile},
		"internal/store/worker/agent":                          {buildsName},
		"internal/store/worker/containerregistrynamespacescan": {readsFile},
		"internal/store/worker/datasource":                     {readsFile},
		"internal/store/worker/executionenvironment":           {readsFile},
		"internal/store/worker/identityrecheck":                {readsFile},
		"internal/store/worker/notification":                   {readsFile},
		"internal/store/worker/registrycredential":             {readsFile},
		"internal/store/worker/session":                        {readsFile, buildsName},
		"internal/store/worker/storageproxy":                   {readsCatalog, readsFile},
	}
}

// generate writes the file of every package and fails on each package whose whole schema
// differs from allowed.
func (s *scanner) generate(allowed map[string][]reason) error {
	var problems []string
	for _, path := range s.module.paths() {
		got, err := s.write(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		dir := strings.TrimPrefix(path, s.module.path+"/")
		problems = append(problems, s.differences(dir, got, allowed[dir])...)
	}
	for _, dir := range slices.Sorted(maps.Keys(allowed)) {
		if _, ok := s.module.packages[s.module.path+"/"+dir]; !ok {
			problems = append(problems, dir+": in the list, and not a package of the module")
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return errors.New("the whole schema differs from the list of " + allowFile + "\n" + strings.Join(problems, "\n"))
}

// differences compares the causes of a package with the reasons the list has for it.
func (s *scanner) differences(dir string, got registration, listed []reason) []string {
	if len(got.causes) == 0 {
		if listed == nil {
			return nil
		}
		return []string{fmt.Sprintf("%s: %s: in the list, and does not need the whole schema", got.call, dir)}
	}
	var out []string
	for _, c := range got.causes {
		if slices.Contains(listed, c.reason) {
			continue
		}
		state := "its reason is not in the list"
		if listed == nil {
			state = "not in the list"
		}
		at := got.call
		if c.at.IsValid() {
			at = s.location(c.at)
		}
		out = append(out, fmt.Sprintf("%s: %s: %s: %s", at, dir, state, c.text))
	}
	for _, old := range listed {
		if !slices.ContainsFunc(got.causes, func(c cause) bool { return c.reason == old }) {
			out = append(out, fmt.Sprintf("%s: %s: the list has a reason that no longer holds: %s", got.call, dir, old))
		}
	}
	return out
}

// location is the file and line of a position, from the root of the module.
func (s *scanner) location(at token.Position) string {
	return fmt.Sprintf("%s:%d", s.relative(at.Filename), at.Line)
}

func (s *scanner) relative(path string) string {
	out, err := filepath.Rel(s.module.root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(out)
}
