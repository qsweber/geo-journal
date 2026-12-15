package auth

import "testing"

func TestGetCognitoConfig(t *testing.T) {
	t.Setenv("AWS_REGION", "us-west-2")
	t.Setenv("COGNITO_USER_POOL_ID", "us-west-2_abc")
	t.Setenv("COGNITO_CLIENT_ID", "client")

	config, err := GetCognitoConfig()
	if err != nil {
		t.Fatal(err)
	}
	if config.Region != "us-west-2" || config.UserPoolID != "us-west-2_abc" || config.ClientID != "client" {
		t.Fatalf("unexpected config: %+v", config)
	}
}

func TestGetCognitoConfigMissing(t *testing.T) {
	for _, name := range []string{"AWS_REGION", "COGNITO_USER_POOL_ID", "COGNITO_CLIENT_ID"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("AWS_REGION", "us-west-2")
			t.Setenv("COGNITO_USER_POOL_ID", "us-west-2_abc")
			t.Setenv("COGNITO_CLIENT_ID", "client")
			t.Setenv(name, "")

			if _, err := GetCognitoConfig(); err == nil {
				t.Fatalf("expected an error without %s", name)
			}
		})
	}
}
