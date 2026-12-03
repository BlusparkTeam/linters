# Linters

The same linting rules for all your teams!

## Installation

No dependency required.

```console
curl -s https://raw.githubusercontent.com/BlusparkTeam/linters/main/scripts/download.sh|bash
chmod +x linters
```

Or download the correct binary for your platform in the [release page](https://github.com/BlusparkTeam/linters/releases).

`linters --version` prints the installed version (`dev` for a local build).


Some linters use Docker to run, so you need to have Docker installed on your machine.

## Getting started

Generate a `.linters.yaml` the configuration file:

```console
linters init
```

Edit the `.linter.yaml` file to fit your needs.

For example:

```yaml
lints:
  php:
    version: "8.1"
    src:
      - src1
      - my_another_directory
    rules:
      - no-syntax-error
      - no-dump
      - no-exit
      - psr12
  javascript:
    version: "22"
    src:
      - ./
    rules:
      - oxlint
      - eslint
```

`version` is quoted (`8.10` unquoted would read as `8.1`). It is required for `php` by `psr1`, `psr2`, `psr12`, `phpcs`, `symfony` and `no-syntax-error`, as PHP images have no `latest` tag; for `javascript` it defaults to `"22"`.

An unknown language, key or rule, or a `src` folder that does not exist, stops `lint` and `fix` with an error: a typo never silently disables a check.

`eslint` runs the project's own `node_modules/.bin/eslint` in a `node:<version>-alpine` container, so run `yarn install` (or `npm install`) first.

`oxlint` also needs `yarn install` (or `npm install`) first: it runs the project's own `node_modules/.bin/oxlint` in a `node:<version>-slim` container. When that binary cannot load its native binding (`node_modules` installed on macOS or Windows only holds that host's binding), it falls back to `npx` at the exact version installed in `node_modules/oxlint`, never a newer one. `npx` downloads oxlint once per version into the `linters-npm-cache` Docker volume (about 7 s on the first run, then about 1 s); an interrupted download is repaired on the next run. Remove the volume with `docker volume rm linters-npm-cache`.

`no-dump`, `no-exit` and `no-syntax-error` skip `vendor` and `node_modules` folders.

`no-dump` reports calls of `var_dump`, `xdebug_var_dump`, `debug_zval_dump`, `dump`, `bdump`, `barDump`, `dd`, and the static `dump`/`barDump` of `VarDumper`, `Debugger`, `Dumper`, `Kint` and `Debug`; `no-exit` reports `exit` and `die`. Both look at PHP code only, not comments, strings, attributes (`#[…]`) or HTML outside `<?php … ?>`, and ignore methods (`$dumper->dump(`, `Yaml::dump(`), declarations (`function dump(`, `const EXIT`) and named arguments (`foo(exit: true)`). They follow symbolic links. Not handled: a double-quoted key inside an interpolation (`"{$a["#x"]}"`), `#[` starting a comment (PHP 7), a constant declared after a comma (`const A = 1, EXIT = 2;`) or with a type or comment longer than about 50 characters before its name, and data after `__halt_compiler();`.

Then lint your files:

```console
linters lint
```

## Auto-fix

Some linters can fix the code for you:

```console
linters fix
```

## Integration with git


You can initialize a pre-commit (by default) hook with:

```console
linters install
```
You can specify hooks to create with options `--pre-commit`, `--pre-push`

## Rules

Get the list of rules with:

```bash
linters rules
```

Today, the following linters are available:


| Name              | Description                               |
|-------------------|-------------------------------------------|
| `no-dump`         | Check for var_dump, dump or dd in code    |
| `no-syntax-error` | Check for syntax errors in PHP files      |
| `no-exit`         | Check for exit or die in code             |
| `psr12`           | Check for PSR12 compliance                |
| `psr1`            | Check for PSR1 compliance                 |
| `psr2`            | Check for PSR2 compliance                 |
| `symfony`         | Check for PHPCS @Symfony rules compliance |
| `phpstan`         | Run PHPStan analysis                      |
| `phpcs`           | Run PHP CS Fixer                          |
| `eslint`          | Run ESLint                                |
| `oxlint`          | Run oxlint (errors only)                  |
| `ast-metrics`     | Runs AstMetrics static analysis           |

Only `ast-metrics` writes reports, in `build/linters/`: each run removes that folder, and it exists only after a run with `ast-metrics`. `linters` does not create `build/` otherwise: a custom command that writes there must create it (`mkdir -p build`). `ast-metrics` writes one HTML report per src folder, in `build/linters/astmetrics/<src folder>` with `/` replaced by `_` (`front/app` gives `front_app`, `./` gives `_root`); a src folder outside the current directory goes to `build/linters/astmetrics/_outside/`, with `..` as `up` (`../shared` gives `_outside/up_shared`).
It downloads ast-metrics v0.44.0 once into the user's cache folder (`~/.cache/linters` on Linux, `~/Library/Caches/linters` on macOS), and checks its sha256 against the one pinned in linters (the release's digest at v0.44.0) before every run: a binary that does not match is downloaded again, never run.


## License

Linters is open-source software [licensed under the MIT license](LICENSE)

## Sponsors

![Consoneo logo](./docs/consoneo_logo.jpeg)

The digital SaaS platform for financing and managing energy renovation aid
