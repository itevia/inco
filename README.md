# Welcome to inco

**inco** tests scripts and provides the resources to the associated SAP integration flow.<br/>
To be used in CICD pipelines to easily test and upload every script used in you SAP iflow.<br/>
**inco** will search a manifest file inco.yaml where it is invoked.

# Getting started

## Install Dependencies

Install groovy<br/>
```sudo apt-get install groovy```<br/>
Then verify installation<br/>
```groovy --version```



## Install inco

```go install https://github.com/itevia/inco/cmd/inco@latest```

or

```sudo curl -L https://github.com/itevia/inco/releases/download/v0.0.3/inco-linux-amd64 -o /usr/local/bin/inco && sudo chmod +x /usr/local/bin/inco```


## Required Configuration

### Where to find information

Client ID, Client Secret, Token URL, URL can be found in **SAP BTP Cockpit -> Instances and Subscriptions -> Instances**.<br/>
Display or create the Key related to the **Service SAP Process Integration Runtime**, plan **api**.
![where key](./img/keywhere.png)

Clicking on key(s), the information will be displayed:<br/>
![what key](./img/keywhat.png)


### Environment variables

| Field Name | Additional info    |
|------------|--------------------|
| CPI_CLIENT_ID       |  |
| CPI_CLIENT_SECRET   |  |
|CPI_TOKEN_URL| safer - loaded if not in the yaml config (tokenURL) |
|CPI_API_URL| safer - loaded if not in the yaml config (url) |


### Project configuration file - Manifest

Create a inco.yaml file at root of your project

#### Root Object

| Field Name | Type | Additional info    |
|------------|------|--------------------|
| tokenURL       |string| Required 
| url      |string| Required
| testPaths       |[string]| Required - list of paths to find test scripts to run
| uploadScripts      |[Iflow]| Required - list of UploadScript
| artifacts      |[Artifact]| Optional - list of artifacts to download with `inco pull` and send back with `inco push`

#### Iflow Object

| Field Name | Type | Additional info |
|------------|------|-----------------|
| id       |string| Required - 
| version      |string| Required - `active` or `x.x.x`
| scripts     |[Script]| Required - 

#### Script Object

| Field Name | Type | Additional info |
|------------|------|-----------------|
| id       |string| Required - 
| type      |string| Required - `groovy`
| path     |string| Required - path to find script to upload

#### Artifact Object

Only integration flows (iFlows) are supported for now.

| Field Name | Type | Additional info |
|------------|------|-----------------|
| id       |string| Required - iFlow ID
| package      |string| Required - folder name used to store the artifact: `packages/<package>/<id>/`
| version     |string| Required - `active` or `x.x.x`



## Manifest usage preview
Below you can see a manifest **inco** will use as input.<br>
The manifest must be at project root.

```
tokenURL: https://<tenant>.authentication.eu10.hana.ondemand.com
url: https://<tenant>.hana.ondemand.com
testPaths:
  - tools/runTests.groovy
uploadScripts:
  - id: <IFLOW ID>
    version: active
    scripts:
      - id: script1.groovy
        type: groovy
        path: src/script1.groovy
      - id: script2.groovy
        type: groovy
        path: src/script2.groovy
artifacts:
  - id: <IFLOW ID>
    package: <PACKAGE NAME>
    version: active
```

## Pull artifacts

```inco pull```

For each entry of `artifacts`, **inco** downloads the iFlow at the requested version and extracts it into `<projectRoot>/packages/<package>/<id>/`:

```
packages/
  <package>/
    <id>/
      META-INF/MANIFEST.MF
      src/main/resources/...
```

> **Warning**: an existing `packages/<package>/<id>/` folder is fully replaced by the downloaded content, so local changes not pushed to the tenant are lost. Commit before pulling.

If an artifact fails, the other artifacts are still pulled and the command exits with an error.

## Push artifacts

```inco push```

For each entry of `artifacts`, **inco** zips the local folder `<projectRoot>/packages/<package>/<id>/` and replaces the content of the iFlow `<id>` on the tenant:

- the content is always sent to the iFlow draft (`active` version); the entry's `version` is only used by `inco pull` and is ignored here,
- the iFlow must already exist on the tenant: push only updates, it never creates an iFlow,
- push does not deploy the iFlow to the runtime.

> **Warning**: push overwrites the tenant draft. Changes made in the Web UI since your last `inco pull` are lost. Pull before editing, and push from a committed state.

The update fails if the iFlow is locked, for example when someone has it open in edit mode in the Web UI. The tenant's error message is printed.

If an artifact fails (invalid entry, missing local folder, rejected update), the other artifacts are still pushed and the command exits with an error.
