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
	ZoneID  string

	// The domain the Cognito user pool and SES email identity are named after (and that
	// verification email is sent from). It must not change: the pool and identity were adopted
	// from geo-journal-web and keep their original names.
	FrontendDomainName string

	// Hostname geo-journal-web serves the site at. Passkeys are bound to it (the WebAuthn
	// relying party ID), so it must match geo-journal-web's cdk/config/*.json siteDomain.
	SiteDomainName string

	UploadBucketName string

	// Already-existing Cognito/SES resources being relocated from geo-journal-web's Pulumi
	// state into this stack.
	CognitoUserPoolID       string
	CognitoUserPoolClientID string
	SESVerificationToken    string
}

func main() {
	app := awscdk.NewApp(nil)

	account := "120356305272"

	NewGeoJournalStack(app, "geo-journal-dev", EnvConfig{
		Env:                     "dev",
		Account:                 account,
		Region:                  "us-west-2",
		ZoneID:                  "Z07290422T6PHN4TKVNW0",
		FrontendDomainName:      "dev-geojournal.quinnweber.com",
		SiteDomainName:          "geojournal-dev.quinnweber.com",
		UploadBucketName:        "geo-journal-dev-uploads",
		CognitoUserPoolID:       "us-west-2_cZd2FyC4g",
		CognitoUserPoolClientID: "1lg8ab88foqkg9upe0v3t7krs6",
		SESVerificationToken:    "P+vE8JXBsoTf9G5Swd9upRPr5KdHZZRnIT5Nyz4CHmQ=",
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
		ZoneID:                  "Z07290422T6PHN4TKVNW0",
		FrontendDomainName:      "geojournal.quinnweber.com",
		SiteDomainName:          "geojournal.quinnweber.com",
		UploadBucketName:        "geo-journal-prod-uploads",
		CognitoUserPoolID:       "us-west-2_E17RlloBP",
		CognitoUserPoolClientID: "4chj22ktu0op51bs8obgrn46p0",
		SESVerificationToken:    "uKKn/6jG9xnXTSbgVuYiPV8qlbJwQCt091Ko+kH43U0=",
	}, &awscdk.StackProps{
		Env: &awscdk.Environment{
			Account: jsii.String(account),
			Region:  jsii.String("us-west-2"),
		},
	})

	app.Synth(nil)
}
