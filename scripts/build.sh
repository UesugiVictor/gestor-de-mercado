#!/bin/sh
# Gera o .app do Gestor de Mercado em dist/ (padrão do Orby, sem Wails CLI).
# Uso: scripts/build.sh [vX.Y.Z]   (sem argumento: v0.1.0)
set -eu
cd "$(dirname "$0")/.."

versao="${1:-v0.1.0}"
case "$versao" in
	v[0-9]*.[0-9]*.[0-9]*) ;;
	*) echo "Informe a versão no formato vX.Y.Z" >&2; exit 1 ;;
esac

echo "Rodando testes e vet"
go test ./...
go vet ./...

echo "Gerando ícone"
go run ./cmd/gerar-icone
mkdir -p recursos/icon.iconset
for s in 16 32 128 256 512; do
	sips -z "$s" "$s" recursos/appicon.png --out "recursos/icon.iconset/icon_${s}x${s}.png" >/dev/null
	d=$((s * 2))
	sips -z "$d" "$d" recursos/appicon.png --out "recursos/icon.iconset/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns recursos/icon.iconset -o recursos/iconfile.icns
rm -rf recursos/icon.iconset

rm -rf dist
mkdir -p dist
app="dist/Gestor de Mercado.app"
echo "Gerando $app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp recursos/iconfile.icns "$app/Contents/Resources/"
CGO_ENABLED=1 GOOS=darwin GOARCH="$(go env GOARCH)" go build -trimpath -tags desktop,production \
	-ldflags "-w -s -X main.versao=$versao" -o "$app/Contents/MacOS/gestor-de-mercado" ./cmd/gestor
numero="${versao#v}"
sed "s#<string>0.0.0</string>#<string>$numero</string>#" recursos/Info.plist > "$app/Contents/Info.plist"
xattr -cr "$app"
codesign --force --deep -s - "$app" 2>/dev/null
codesign --verify --deep --strict "$app"

echo "Conferindo"
saida="$("$app/Contents/MacOS/gestor-de-mercado" -versao)"
if [ "$saida" != "$versao" ]; then
	echo "O executável diz ser $saida, e não $versao." >&2
	exit 1
fi
echo "Pronto: $app ($versao)"