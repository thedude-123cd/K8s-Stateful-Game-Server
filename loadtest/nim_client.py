"""Lightweight NVIDIA NIM API client for 120-CCU (30x 2v2) bot load-test profile generation (TN2)."""

import json
import os
import random
import re
import socket
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

DEFAULT_BASE_URL = "https://integrate.api.nvidia.com/v1"
DEFAULT_MODEL = "nvidia/nemotron-3-ultra-550b-a55b"
DEFAULT_TIMEOUT = 120
RETRYABLE_HTTP_CODES = {429, 500, 502, 503, 504}

# TN2 Constants
TOTAL_ROOMS = 30
TOTAL_BOTS = 120
HONEST_BOTS = 96
CHEATER_BOTS = 24
ATTACK_TYPES = [
    "nan_injection",
    "replay_attack",
    "speedhack",
    "wallhack_info_request",
    "auth_flood"
]


def _load_dotenv_if_present(dotenv_path: Path) -> None:
    """Populate os.environ from a local .env file only for keys not already set."""
    if not dotenv_path.is_file():
        return
    for raw_line in dotenv_path.read_text(encoding="utf-8").splitlines():
        line = raw_line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        k, v = line.split("=", 1)
        k = k.strip()
        v = v.strip('"').strip("'")
        if k and k not in os.environ:
            os.environ[k] = v


def _get_config() -> tuple[str, str, str, int]:
    """Read NVIDIA NIM credentials, model, and timeout strictly from environment variables."""
    repo_root = Path(__file__).resolve().parent.parent
    _load_dotenv_if_present(repo_root / ".env")
    api_key = os.environ.get("NVIDIA_API_KEY", "").strip()
    if not api_key:
        raise RuntimeError("Missing NVIDIA_API_KEY environment variable.")
    base_url = os.environ.get("NVIDIA_BASE_URL", DEFAULT_BASE_URL).strip().rstrip("/")
    model = os.environ.get("NVIDIA_MODEL", DEFAULT_MODEL).strip()
    timeout_raw = os.environ.get("NVIDIA_TIMEOUT", str(DEFAULT_TIMEOUT)).strip()
    try:
        timeout = max(10, int(timeout_raw))
    except ValueError:
        timeout = DEFAULT_TIMEOUT
    return api_key, base_url, model, timeout


def _parse_sse_stream(resp) -> str:
    """Read an SSE streaming response and concatenate assistant delta.content chunks."""
    chunks: list[str] = []
    for raw_line in resp:
        line = raw_line.decode("utf-8", errors="replace").strip()
        if not line or not line.startswith("data:"):
            continue
        data_str = line[5:].strip()
        if data_str == "[DONE]":
            break
        try:
            event = json.loads(data_str)
        except json.JSONDecodeError:
            continue
        choices = event.get("choices") or []
        if not choices:
            continue
        delta = choices[0].get("delta") or {}
        if "content" in delta and delta["content"]:
            chunks.append(delta["content"])
        elif "message" in choices[0]:
            msg_content = (choices[0].get("message") or {}).get("content")
            if msg_content:
                chunks.append(msg_content)
    return "".join(chunks).strip()


def chat_completion(
    messages: list[dict[str, str]],
    *,
    temperature: float = 0.2,
    max_tokens: int = 2048,
    timeout: int | None = None,
    json_mode: bool = False,
    stream: bool = True,
    max_retries: int = 3,
) -> str:
    """Call NVIDIA NIM /chat/completions with SSE streaming and exponential-backoff retries."""
    api_key, base_url, model, cfg_timeout = _get_config()
    eff_timeout = timeout if timeout is not None else cfg_timeout

    payload: dict = {
        "model": model,
        "messages": messages,
        "temperature": temperature,
        "max_tokens": max_tokens,
        "stream": stream,
    }
    if json_mode:
        payload["response_format"] = {"type": "json_object"}

    body_bytes = json.dumps(payload).encode("utf-8")
    headers = {
        "Authorization": f"Bearer {api_key}",
        "Content-Type": "application/json",
        "Accept": "text/event-stream" if stream else "application/json",
    }

    last_exc: Exception | None = None
    for attempt in range(max_retries):
        req = urllib.request.Request(
            f"{base_url}/chat/completions",
            data=body_bytes,
            headers=headers,
            method="POST",
        )
        try:
            with urllib.request.urlopen(req, timeout=eff_timeout) as resp:
                content_type = resp.headers.get("Content-Type", "")
                if stream and "text/event-stream" in content_type.lower():
                    return _parse_sse_stream(resp)
                body = json.loads(resp.read().decode("utf-8"))
                choices = body.get("choices") or []
                if not choices:
                    raise RuntimeError("NVIDIA NIM returned empty choices.")
                return ((choices[0].get("message") or {}).get("content") or "").strip()
        except urllib.error.HTTPError as exc:
            detail = exc.read().decode("utf-8", errors="replace")[:300]
            if exc.code in RETRYABLE_HTTP_CODES and attempt < max_retries - 1:
                last_exc = RuntimeError(f"NVIDIA NIM HTTP {exc.code}: {detail}")
                if exc.code == 429:
                    retry_after = exc.headers.get("Retry-After") if exc.headers else None
                    delay = 10.0 * (2 ** attempt) + random.uniform(0.5, 2.5)
                    if retry_after:
                        try:
                            delay = max(10.0, float(retry_after))
                        except ValueError:
                            pass
                else:
                    delay = (2 ** (attempt + 1)) + random.uniform(0.1, 0.5)
                time.sleep(delay)
                continue
            raise RuntimeError(f"NVIDIA NIM HTTP {exc.code}: {detail}") from exc
        except (TimeoutError, socket.timeout, urllib.error.URLError) as exc:
            last_exc = exc
            if attempt < max_retries - 1:
                time.sleep((2 ** (attempt + 1)) + random.uniform(0.1, 0.5))
                continue
            raise

    raise RuntimeError(f"NVIDIA NIM request failed after {max_retries} attempts: {last_exc}")


def _extract_json(raw_text: str) -> dict:
    """Strip optional markdown fences and parse the first valid JSON object."""
    cleaned = raw_text.strip()
    fence_match = re.search(r"```(?:json)?\s*([\s\S]*?)```", cleaned)
    if fence_match:
        cleaned = fence_match.group(1).strip()
    start = cleaned.find("{")
    if start != -1:
        cleaned = cleaned[start:]
    obj, _ = json.JSONDecoder().raw_decode(cleaned)
    return obj


def generate_tn2_bot_profiles(output_path: Path) -> dict:
    """Generate and validate 120 bot profiles (96 honest + 24 cheaters) for 30 2v2 rooms (TN2).
    
    Distribution:
    - 24 rooms: 3 honest + 1 cheater = 4 bots (96 bots in these rooms)
    - 6 rooms: 4 honest + 0 cheaters = 4 bots (24 bots in these rooms)
    - Total: 30 rooms x 4 bots = 120 bots
    - Honest: 24x3 + 6x4 = 72 + 24 = 96 honest bots
    - Cheaters: 24x1 = 24 cheaters
    - 5 attack types: nan_injection, replay_attack, speedhack, wallhack_info_request, auth_flood
    """
    print("Generating TN2 load test profiles: 30 rooms x 4 bots = 120 bots (96 honest + 24 cheaters)")
    
    rooms = []
    bot_id = 1
    
    attack_counts = {at: 0 for at in ATTACK_TYPES}
    
    # First 24 rooms: 3 honest + 1 cheater
    cheater_rooms = 24
    extra_honest_rooms = TOTAL_ROOMS - cheater_rooms  # 6 rooms with 4 honest
    
    for room_idx in range(TOTAL_ROOMS):
        room_id = f"room-{room_idx+1:02d}"
        bots = []
        
        # Determine number of honest bots for this room
        if room_idx < cheater_rooms:
            honest_count = 3
            has_cheater = True
        else:
            honest_count = 4
            has_cheater = False
        
        # Add honest bots
        for i in range(honest_count):
            team = "blue"
            if (room_idx < 15 and i >= 2) or (room_idx >= 15 and i >= 1):
                team = "red"
            
            bots.append({
                "bot_id": f"bot-{bot_id:04d}",
                "behavior": "honest",
                "team": team,
                "send_rate_hz": 20,
                "speed_multiplier": 1.0,
                "jitter_ms": 15,
                "burst_size": 1,
                "attack_type": "none"
            })
            bot_id += 1
        
        # Add cheater for first 24 rooms
        if has_cheater:
            attack_type_idx = room_idx % len(ATTACK_TYPES)
            attack_type = ATTACK_TYPES[attack_type_idx]
            attack_counts[attack_type] += 1
            
            team = "red" if room_idx % 2 == 1 else "blue"
            
            # Attack-specific parameters
            if attack_type == "nan_injection":
                send_rate, speed_mult, jitter, burst = 20, 1.0, 5, 1
            elif attack_type == "replay_attack":
                send_rate, speed_mult, jitter, burst = 20, 1.0, 5, 1
            elif attack_type == "speedhack":
                send_rate, speed_mult, jitter, burst = 20, 2.5, 5, 1
            elif attack_type == "wallhack_info_request":
                send_rate, speed_mult, jitter, burst = 60, 1.0, 5, 2
            elif attack_type == "auth_flood":
                send_rate, speed_mult, jitter, burst = 200, 1.0, 1, 10
            else:
                send_rate, speed_mult, jitter, burst = 20, 1.0, 15, 1
            
            bots.append({
                "bot_id": f"bot-{bot_id:04d}",
                "behavior": "cheater",
                "team": team,
                "send_rate_hz": send_rate,
                "speed_multiplier": speed_mult,
                "jitter_ms": jitter,
                "burst_size": burst,
                "attack_type": attack_type
            })
            bot_id += 1
        
        rooms.append({
            "room_id": room_id,
            "tick_rate_hz": 20,
            "bots": bots
        })
    
    # Validate counts
    total_honest = sum(1 for r in rooms for b in r["bots"] if b["behavior"] == "honest")
    total_cheaters = sum(1 for r in rooms for b in r["bots"] if b["behavior"] == "cheater")
    total_bots = total_honest + total_cheaters
    
    print(f"  Total bots: {total_bots} (honest: {total_honest}, cheaters: {total_cheaters})")
    print(f"  Cheater distribution: {attack_counts}")
    
    if total_honest != HONEST_BOTS or total_cheaters != CHEATER_BOTS or total_bots != TOTAL_BOTS:
        raise ValueError(f"Count mismatch: expected {HONEST_BOTS} honest + {CHEATER_BOTS} cheaters = {TOTAL_BOTS}, got {total_honest} + {total_cheaters} = {total_bots}")
    
    data = {
        "total_rooms": TOTAL_ROOMS,
        "total_bots": TOTAL_BOTS,
        "honest_bots": HONEST_BOTS,
        "cheater_bots": CHEATER_BOTS,
        "rooms": rooms
    }
    
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    return data


def generate_sample_bot_profiles(output_path: Path) -> dict:
    """Generate and validate 4 bot profiles (3 honest + 1 cheater) for one 2v2 room (legacy)."""
    prompt = (
        "Generate a valid JSON object ONLY (no prose) for 1 online 2v2 game room load-test "
        "with key 'room_id': 'room-01', 'tick_rate_hz': 20, and key 'bots' containing exactly "
        "4 objects: 3 honest bots (behavior='honest', team='blue' or 'red', 2 each total, "
        "send_rate_hz=20, speed_multiplier=1.0, jitter_ms=15, burst_size=1, attack_type='none') "
        "and 1 cheater bot (behavior='cheater', send_rate_hz=120, speed_multiplier=2.5, "
        "jitter_ms=5, burst_size=8, attack_type='speedhack_and_packet_spam'). "
        "Include 'bot_id' for each bot."
    )
    raw = chat_completion(
        [
            {"role": "system", "content": "Return strict valid RFC 8259 JSON only."},
            {"role": "user", "content": prompt},
        ],
        temperature=0.0,
        max_tokens=2048,
        json_mode=True,
        stream=True,
    )
    data = _extract_json(raw)
    bots = data.get("bots", [])
    if len(bots) != 4:
        raise ValueError(f"Expected 4 bot profiles, got {len(bots)}")
    honest_count = sum(1 for b in bots if b.get("behavior") == "honest")
    cheater_count = sum(1 for b in bots if b.get("behavior") == "cheater")
    if honest_count != 3 or cheater_count != 1:
        raise ValueError(f"Expected 3 honest + 1 cheater, got {honest_count} honest + {cheater_count} cheater")

    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    return data


def main() -> int:
    import argparse
    parser = argparse.ArgumentParser(description="Generate bot profiles for load testing")
    parser.add_argument("--tn2", action="store_true", help="Generate full TN2 profiles (120 bots, 30 rooms)")
    parser.add_argument("--output", type=str, default=None, help="Output file path")
    args = parser.parse_args()
    
    if args.tn2:
        out_file = Path(args.output) if args.output else Path(__file__).resolve().parent / "tn2_bot_profiles.json"
        data = generate_tn2_bot_profiles(out_file)
        print(f"Generated TN2 profiles: {data['total_bots']} bots across {data['total_rooms']} rooms -> {out_file}")
    else:
        out_file = Path(args.output) if args.output else Path(__file__).resolve().parent / "sample_bot_profiles.json"
        data = generate_sample_bot_profiles(out_file)
        print(f"Generated {len(data['bots'])} bot profiles -> {out_file}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
