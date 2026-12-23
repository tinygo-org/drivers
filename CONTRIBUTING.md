# How to contribute

Thank you for your interest in improving the TinyGo drivers.

Please read these pages first. They apply to this repo too.

- [Contributing guide](https://tinygo.org/docs/guides/contributing/)
- [AI tool policy](https://tinygo.org/docs/guides/contributing/ai-tool-use/), if you use such tools

The rest of this page covers what is different for the drivers.

## Add or change a driver

Please open a GitHub issue before you start on a new driver. Someone else may already be working on it.

Before you port or write a driver, read [Driver Design for TinyGo](https://tinygo.org/docs/guides/driver-design).

A new driver also needs these.

- An example in `examples/<device>`
- A line in `smoketest.sh` that builds the example
- Unit tests where possible. The `tester` package has fake I2C devices.

## Branches

Start your branch from `dev` and open the pull request against `dev`. The `release` branch has the latest released version.

## How to run tests

You need TinyGo installed. This checks the format, runs the unit tests, and builds all examples.

```
make test
```

To test only the driver you changed, use Go directly.

```
go test ./<device>
```
