package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/itevia/inco/internal"
)

const (
	// Env variables to access CPI
	ENV_CPI_USER      = "CPI_CLIENT_ID"
	ENV_CPI_PASSWORD  = "CPI_CLIENT_SECRET"
	ENV_CPI_TOKEN_URL = "CPI_TOKEN_URL"
	ENV_CPI_API_URL   = "CPI_API_URL"

	timeout         = time.Second * 10
	downloadTimeout = time.Second * 60
)

const configPath = "inco.yaml"

func runTests() error {
	cfgBytes, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	config := internal.LoadConfig(cfgBytes)
	if !internal.ExecuteTests(config.TestPaths, os.Stdout, os.Stderr) {
		return fmt.Errorf("tests failed")
	}
	return nil
}

// loadConfigWithEnv reads the manifest and completes it with CPI env variables.
func loadConfigWithEnv() (config internal.Config, clientID, clientSecret string, err error) {
	cfgBytes, err := os.ReadFile(configPath)
	if err != nil {
		return internal.Config{}, "", "", err
	}
	config = internal.LoadConfig(cfgBytes)
	if config.IntegrationSuiteTokenURL == "" {
		config.IntegrationSuiteTokenURL = os.Getenv(ENV_CPI_TOKEN_URL)
	}
	if config.IntegrationSuiteAPIURL == "" {
		config.IntegrationSuiteAPIURL = os.Getenv(ENV_CPI_API_URL)
	}
	return config, os.Getenv(ENV_CPI_USER), os.Getenv(ENV_CPI_PASSWORD), nil
}

func runUploads() error {
	config, clientID, clientSecret, err := loadConfigWithEnv()
	if err != nil {
		return err
	}
	btpclient := internal.NewBTPClient(&http.Client{Timeout: timeout}, config.IntegrationSuiteTokenURL, config.IntegrationSuiteAPIURL, clientID, clientSecret)
	if err := internal.UploadScripts(btpclient, os.ReadFile, config.UploadScripts); err != nil {
		return err
	}
	fmt.Println("Upload completed !")
	return nil
}

func runPull() error {
	config, clientID, clientSecret, err := loadConfigWithEnv()
	if err != nil {
		return err
	}
	if len(config.Artifacts) == 0 {
		fmt.Println("No artifacts declared in", configPath)
		return nil
	}
	btpclient := internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, config.IntegrationSuiteTokenURL, config.IntegrationSuiteAPIURL, clientID, clientSecret)
	if err := internal.PullArtifacts(btpclient, ".", config.Artifacts); err != nil {
		return err
	}
	fmt.Println("Pull completed !")
	return nil
}

func runPush() error {
	config, clientID, clientSecret, err := loadConfigWithEnv()
	if err != nil {
		return err
	}
	if len(config.Artifacts) == 0 {
		fmt.Println("No artifacts declared in", configPath)
		return nil
	}
	btpclient := internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, config.IntegrationSuiteTokenURL, config.IntegrationSuiteAPIURL, clientID, clientSecret)
	if err := internal.PushArtifacts(btpclient, ".", config.Artifacts); err != nil {
		return err
	}
	fmt.Println("Push completed !")
	return nil
}

func runE2EDeploy(suite string, deployTimeout time.Duration) error {
	suites, err := internal.ParseSuites(suite)
	if err != nil {
		return err
	}
	config, clientID, clientSecret, err := loadConfigWithEnv()
	if err != nil {
		return err
	}
	if len(internal.SelectE2E(config.Artifacts, suites)) == 0 {
		if suite == "" {
			fmt.Println("No end-to-end deployment declared in", configPath)
		} else {
			fmt.Printf("No end-to-end deployment declared for the %s suite in %s\n", suite, configPath)
		}
		return nil
	}
	btpclient := internal.NewBTPClient(&http.Client{Timeout: downloadTimeout}, config.IntegrationSuiteTokenURL, config.IntegrationSuiteAPIURL, clientID, clientSecret)
	if err := internal.DeployE2E(btpclient, ".", config.Artifacts, suites, deployTimeout); err != nil {
		return err
	}
	fmt.Println("End-to-end deployment completed !")
	return nil
}
