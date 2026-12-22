-- KEYS[1] = bucket key (e.g. "ratekeeper:tb:user:123")
-- ARGV[1] = capacity (max tokens)
-- ARGV[2] = refill_per_sec
-- ARGV[3] = now_ms (unix millis)
-- ARGV[4] = ttl_ms (how long Redis keeps this key after last touch)
--
-- State stored as a hash: tokens (float), last_refill_ms (int)
-- Returns: { allowed, remaining, reset_at_ms }

local key           = KEYS[1]
local capacity      = tonumber(ARGV[1])
local refill_per_ms = tonumber(ARGV[2]) / 1000.0
local now_ms        = tonumber(ARGV[3])
local ttl_ms        = tonumber(ARGV[4])

local data = redis.call('HMGET', key, 'tokens', 'last_refill_ms')
local tokens = tonumber(data[1])
local last_refill_ms = tonumber(data[2])

if tokens == nil then
  tokens = capacity
  last_refill_ms = now_ms
end

local elapsed_ms = math.max(0, now_ms - last_refill_ms)
tokens = math.min(capacity, tokens + elapsed_ms * refill_per_ms)
last_refill_ms = now_ms

local allowed = 0
local reset_at_ms = 0

if tokens >= 1.0 then
  tokens = tokens - 1.0
  allowed = 1
  local deficit = capacity - tokens
  reset_at_ms = now_ms + math.ceil(deficit / refill_per_ms)
else
  local deficit = 1.0 - tokens
  reset_at_ms = now_ms + math.ceil(deficit / refill_per_ms)
end

redis.call('HMSET', key, 'tokens', tokens, 'last_refill_ms', last_refill_ms)
redis.call('PEXPIRE', key, ttl_ms)

return { allowed, math.floor(tokens), reset_at_ms }
