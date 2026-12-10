package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/jsii-runtime-go"
)

// EnvConfig holds the per-stack (dev/prod) settings, plus the physical names/values of
// resources that were adopted into the stack with `cdk import` and must not change.
type EnvConfig struct {
	Env     string
	Account string
	Region  string

	// The domain the Cognito user pool and client names are based on. It must not change: they
	// were adopted from geo-journal-web and keep their original names.
	CognitoNameDomain string

	// The address Cognito sends verification email from. It is on emailDomain, the apex domain.
	EmailFromAddress string

	// Hostname geo-journal-web serves the site at. Passkeys are bound to it (the WebAuthn
	// relying party ID), so it must match geo-journal-web's cdk/config/*.json siteDomain.
	SiteDomainName string

	UploadBucketName string

	// IDs of the adopted Cognito user pool and client.
	CognitoUserPoolID       string
	CognitoUserPoolClientID string
}

// emailDomain is the apex domain mail is sent from. Its SES identity belongs to the
// infrastructure repo's dns stack, so this app only references it.
const emailDomain = "quinnweber.com"

func main() {
	app := awscdk.NewApp(nil)

	account := "120356305272"

	NewGeoJournalStack(app, "geo-journal-dev", EnvConfig{
		Env:                     "dev",
		Account:                 account,
		Region:                  "us-west-2",
		CognitoNameDomain:       "dev-geojournal.quinnweber.com",
		EmailFromAddress:        "geojournal-dev-no-reply@quinnweber.com",
		SiteDomainName:          "geojournal-dev.quinnweber.com",
		UploadBucketName:        "geo-journal-dev-uploads",
		CognitoUserPoolID:       "us-west-2_cZd2FyC4g",
		CognitoUserPoolClientID: "1lg8ab88foqkg9upe0v3t7krs6",
	}, &awscdk.StackProps{
		Env: &awscdk.Environment{
			Account: jsii.String(account),
			Region:  jsii.String("us-west-2"),
		},
	})

	NewGeoJournalStack(app, "geo-journal-prod", EnvConfig{
		Env:                     "prod",
		Account:                 account,
		Region:                  "us-west-2",
		CognitoNameDomain:       "geojournal.quinnweber.com",
		EmailFromAddress:        "geojournal-no-reply@quinnweber.com",
		SiteDomainName:          "geojournal.quinnweber.com",
		UploadBucketName:        "geo-journal-prod-uploads",
		CognitoUserPoolID:       "us-west-2_E17RlloBP",
		CognitoUserPoolClientID: "4chj22ktu0op51bs8obgrn46p0",
	}, &awscdk.StackProps{
		Env: &awscdk.Environment{
			Account: jsii.String(account),
			Region:  jsii.String("us-west-2"),
		},
	})

	app.Synth(nil)
}
