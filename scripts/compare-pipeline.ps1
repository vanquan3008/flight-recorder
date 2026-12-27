# Compare two complete Go benchmark logs. Positive reduction means lower cost.
param(
    [Parameter(Mandatory)][string]$Before,
    [Parameter(Mandatory)][string]$After
)
$ErrorActionPreference = 'Stop'

function Read-PipelineBenchmarks([string]$Path) {
    $lines = Get-Content -LiteralPath $Path
    if ($lines -notcontains 'PASS' -or $lines -match '^FAIL') {
        throw "Expected a complete passing benchmark run in $Path"
    }
    $pattern = '^(BenchmarkSubmitBatch(?:Mixed)?(?:-\d+)?)\s+\d+\s+([\d.]+) ns/op\s+(\d+) B/op\s+(\d+) allocs/op\s*$'
    foreach ($line in $lines) {
        if ($line -match $pattern) {
            [pscustomobject]@{
                Case = $Matches[1]
                'ns/op' = [double]$Matches[2]
                'B/op' = [long]$Matches[3]
                'allocs/op' = [long]$Matches[4]
            }
        }
    }
}

function Get-PipelineMedian([double[]]$Values) {
    $sorted = @($Values | Sort-Object)
    $middle = [int][math]::Floor($sorted.Count / 2)
    if ($sorted.Count % 2) { return $sorted[$middle] }
    return ($sorted[$middle - 1] + $sorted[$middle]) / 2
}

$baseline = @(Read-PipelineBenchmarks $Before)
$candidate = @(Read-PipelineBenchmarks $After)
if (!$baseline.Count -or !$candidate.Count) { throw 'No pipeline samples found. Use -benchmem.' }
foreach ($name in (($baseline + $candidate).Case | Sort-Object -Unique)) {
    $a = @($baseline | Where-Object { $_.Case -eq $name })
    $b = @($candidate | Where-Object { $_.Case -eq $name })
    if (!$a.Count -or $a.Count -ne $b.Count) { throw "Unmatched runs for $name. Check -count and -cpu." }
    foreach ($unit in 'ns/op', 'B/op', 'allocs/op') {
        $old = Get-PipelineMedian $a.$unit
        $new = Get-PipelineMedian $b.$unit
        [pscustomobject]@{
            Case = $name
            N = $a.Count
            Unit = $unit
            Before = $old
            After = $new
            ReductionPct = if ($old -gt 0) { [math]::Round(100 * ($old - $new) / $old, 2) }
        }
    }
}
