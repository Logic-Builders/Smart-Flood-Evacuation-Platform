# Start both services for local MVP demo

# The database must already be running and have the road network (see MVP-RUN.md):
#   docker compose up -d db roads-import
Write-Host "Starting backend on http://localhost:8080 ..."
# APP_ENV=development allows the built-in development login (admin / admin123).
# Never use it on a server: there the API refuses to start without real secrets.
Start-Process powershell -ArgumentList "-NoExit", "-Command", "`$env:APP_ENV='development'; cd '$PSScriptRoot\backend\app'; go run .\cmd\api\main.go"

Start-Sleep -Seconds 3

Write-Host "Starting frontend on http://localhost:3000 ..."
Start-Process powershell -ArgumentList "-NoExit", "-Command", "cd '$PSScriptRoot\frontend'; npm run build; npx serve dist -l 3000"

Write-Host ""
Write-Host "MVP ready:"
Write-Host "  App:    http://localhost:3000"
Write-Host "  API:    http://localhost:8080/health"
Write-Host "  Admin:  admin / admin123 (development mode only)"
