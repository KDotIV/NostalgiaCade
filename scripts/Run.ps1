. "$PSScriptRoot/Build.ps1"
# The desktop opens the bundled suite onboarding terminal on first startup.
dotnet run --project "$repoRoot/src/NostalgiaCade.Desktop" --no-build
if ($LASTEXITCODE) { throw 'Desktop exited with an error.' }
