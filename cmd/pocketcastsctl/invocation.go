package main

import (
	"context"
	"net/http"

	"pocketcastsctl/internal/app"
	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/playerentry"
	"pocketcastsctl/internal/upnextcache"
	"pocketcastsctl/internal/upnextretry"
)

// Each dispatch gets a value copy so probing flags and running a suggested
// action can narrow the execution mode without changing their caller.
type invocation struct {
	commandHost
	worker playerentry.Worker
	browserEnvironment
	helpProbe              *flagHelpProbeState
	listing                upnextcache.Display
	queueOperationContext  func(context.Context) (context.Context, context.CancelFunc)
	credentialStoreFactory func() authn.Store
	browserReaderFactory   func() authn.BrowserReader
	shareTransport         http.RoundTripper
	webControllerFactory   func(browsercontrol.Options) (*browsercontrol.Controller, error)
	openWebLoginBrowser    func(string, string, ...string) error
}

// Browser diagnostics and recovery hints use the same environment as the
// command, including the executable spelling used to launch it.
type browserEnvironment struct {
	invokedCommand       string
	applicationAvailable func(string) bool
	inspectDiaProcess    func(string) diaProcessState
}

func newInvocation(command string) invocation {
	return invocation{
		commandHost: systemHost(),
		browserEnvironment: browserEnvironment{
			invokedCommand:       command,
			applicationAvailable: macOSApplicationAvailable,
			inspectDiaProcess:    detectDiaProcess,
		},
		listing: upnextcache.Listing,
		queueOperationContext: func(parent context.Context) (context.Context, context.CancelFunc) {
			return context.WithTimeout(parent, upnextretry.QueueTimeout)
		},
		credentialStoreFactory: authn.NewKeyringStore,
		browserReaderFactory:   func() authn.BrowserReader { return authn.NewSweetCookieReader() },
		shareTransport:         http.DefaultTransport,
		webControllerFactory:   browsercontrol.New,
	}
}

func (cli invocation) appRuntime() app.Runtime {
	return app.Runtime{
		Store: cli.credentialStoreFactory(),
	}
}
