package main

import "fmt"

const AppVersion = "0.13.0"

var BuildStamp = "dev"

func AppVersionString() string { return fmt.Sprintf("pkm-detail v%s", AppVersion) }

const AppName = "pkm-detail"
