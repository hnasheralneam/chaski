-- Drops the request_json key of assistant messages, a copy of the whole model request that nothing reads.
UPDATE session_events SET payload = payload - 'request_json' WHERE payload ? 'request_json';
