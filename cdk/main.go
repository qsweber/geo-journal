package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/jsii-runtime-go"
)

// EnvConfig holds the per-stack (dev/prod) settings.
type EnvConfig struct {
	Env     string
	Account string
	Region  string

	// SiteDomain is the hostname geo-journal-web serves the site at. It is the user pool's
	// WebAuthn relying party ID, so passkeys only work on that hostname.
	SiteDomain string

	// ExtraUploadOrigins are origins besides https://<SiteDomain> that may upload photos
	// straight to the upload bucket, such as the local dev server.
	ExtraUploadOrigins []string

	// EmailDomain is the apex domain Cognito sends verification email from. Its SES identity is
	// owned by the dns stack in qsweber/infrastructure.
	EmailDomain string
	// EmailFrom is the address on EmailDomain that Cognito's email comes from.
	EmailFrom string
}

func main() {
	app := awscdk.NewApp(nil)

	account := "120356305272"

	NewGeoJournalStack(app, "geo-journal-dev", EnvConfig{
		Env:        "dev",
		Account:    account,
		Region:     "us-west-2",
		SiteDomain: "geojournal-dev.quinnweber.com",
		// geo-journal-web's `npm run dev`, which uses the dev stack.
		ExtraUploadOrigins: []string{"http://localhost:3000"},
		EmailDomain:        "quinnweber.com",
		EmailFrom:          "\"Geo Journal (dev)\" <geojournal-dev-no-reply@quinnweber.com>",
	}, &awscdk.StackProps{
		Env: &awscdk.Environment{
			Account: jsii.String(account),
			Region:  jsii.String("us-west-2"),
		},
	})

	NewGeoJournalStack(app, "geo-journal-prod", EnvConfig{
		Env:         "prod",
		Account:     account,
		Region:      "us-west-2",
		SiteDomain:  "geojournal.quinnweber.com",
		EmailDomain: "quinnweber.com",
		EmailFrom:   "\"Geo Journal\" <geojournal-no-reply@quinnweber.com>",
	}, &awscdk.StackProps{
		Env: &awscdk.Environment{
			Account: jsii.String(account),
			Region:  jsii.String("us-west-2"),
		},
	})

	app.Synth(nil)
}
