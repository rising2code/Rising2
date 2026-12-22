# Builds dist/Rising2_Launcher.exe (needs only Docker), stamped with the git version.
$version = git -C $PSScriptRoot describe --tags --always --dirty=+dirty
docker build --build-arg "VERSION=$version" --output "$PSScriptRoot/dist" $PSScriptRoot
exit $LASTEXITCODE
