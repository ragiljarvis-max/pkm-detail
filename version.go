package main

import "fmt"

const AppVersion = "0.5.1"

var BuildStamp = "dev"

func AppVersionString() string { return fmt.Sprintf("pkm-detail v%s", AppVersion) }

const AppName = "pkm-detail"
