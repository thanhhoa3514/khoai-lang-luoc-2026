-- name: ListAllDailyPuzzles :many
SELECT puzzle_date, seed, generator_version, difficulty, max_technique,
       grid_rows, grid_cols, puzzle, solution_hash, created_at
FROM t_puzzle_daily
ORDER BY puzzle_date;

-- name: GetDailyPuzzle :one
SELECT puzzle_date, seed, generator_version, difficulty, max_technique,
       grid_rows, grid_cols, puzzle, solution_hash, created_at
FROM t_puzzle_daily
WHERE puzzle_date = $1;

-- name: UpsertDailyPuzzle :exec
INSERT INTO t_puzzle_daily (
  puzzle_date, seed, generator_version, difficulty, max_technique,
  grid_rows, grid_cols, puzzle, solution_hash
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8, $9
)
ON CONFLICT (puzzle_date) DO UPDATE
SET seed              = EXCLUDED.seed,
    generator_version = EXCLUDED.generator_version,
    difficulty        = EXCLUDED.difficulty,
    max_technique     = EXCLUDED.max_technique,
    grid_rows         = EXCLUDED.grid_rows,
    grid_cols         = EXCLUDED.grid_cols,
    puzzle            = EXCLUDED.puzzle,
    solution_hash     = EXCLUDED.solution_hash;

-- name: CountUpcomingDailyPuzzles :one
SELECT count(*)::int FROM t_puzzle_daily WHERE puzzle_date >= $1;

-- name: InsertDailyRecord :one
INSERT INTO t_puzzle_daily_record (
  user_id, puzzle_date, solve_ms, hints_used, mistakes, is_archive,
  streak_eligible, tz_offset_min, client_completed_at, device_id
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
)
ON CONFLICT (user_id, puzzle_date) DO NOTHING
RETURNING puzzle_date;

-- name: ListEligibleDailyDates :many
SELECT puzzle_date
FROM t_puzzle_daily_record
WHERE user_id = $1 AND streak_eligible = true
ORDER BY puzzle_date;

-- name: ListUserDailyRecords :many
SELECT puzzle_date, solve_ms, hints_used, mistakes, is_archive, streak_eligible, client_completed_at
FROM t_puzzle_daily_record
WHERE user_id = $1
ORDER BY puzzle_date DESC
LIMIT 500;

-- name: ListDailySolveStatsForDate :many
SELECT user_id, solve_ms
FROM t_puzzle_daily_record
WHERE puzzle_date = $1 AND is_archive = false;

-- name: MergeDailyRecords :exec
INSERT INTO t_puzzle_daily_record (
  user_id, puzzle_date, solve_ms, hints_used, mistakes, is_archive,
  streak_eligible, tz_offset_min, client_completed_at, received_at, device_id
)
SELECT @target_user_id::uuid, s.puzzle_date, s.solve_ms, s.hints_used, s.mistakes, s.is_archive,
       s.streak_eligible, s.tz_offset_min, s.client_completed_at, s.received_at, s.device_id
FROM t_puzzle_daily_record s
WHERE s.user_id = @source_user_id::uuid
ON CONFLICT (user_id, puzzle_date) DO UPDATE
SET solve_ms        = LEAST(t_puzzle_daily_record.solve_ms, EXCLUDED.solve_ms),
    hints_used      = CASE WHEN EXCLUDED.solve_ms < t_puzzle_daily_record.solve_ms THEN EXCLUDED.hints_used ELSE t_puzzle_daily_record.hints_used END,
    mistakes        = CASE WHEN EXCLUDED.solve_ms < t_puzzle_daily_record.solve_ms THEN EXCLUDED.mistakes ELSE t_puzzle_daily_record.mistakes END,
    is_archive      = (t_puzzle_daily_record.is_archive AND EXCLUDED.is_archive),
    streak_eligible = (t_puzzle_daily_record.streak_eligible OR EXCLUDED.streak_eligible) AND NOT (t_puzzle_daily_record.is_archive AND EXCLUDED.is_archive);
