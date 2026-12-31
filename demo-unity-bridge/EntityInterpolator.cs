// Snapshot interpolation + short-horizon dead reckoning for remote 2v2 players under UDP jitter.
using UnityEngine;

namespace StatefulGS.DemoBridge
{
    public class EntityInterpolator : MonoBehaviour
    {
        public float interpolationTickInterval = 0.05f; // 20 Hz server tick
        private Vector3 _prevPos;
        private Vector3 _targetPos;
        private Vector3 _lastVelocity;
        private float _elapsed;

        public void PushAuthoritativeSnapshot(Vector3 pos, Vector3 velocity)
        {
            _prevPos = transform.position;
            _targetPos = pos;
            _lastVelocity = velocity;
            _elapsed = 0f;
        }

        private void Update()
        {
            _elapsed += Time.deltaTime;
            float alpha = _elapsed / Mathf.Max(0.001f, interpolationTickInterval);
            if (alpha <= 1f)
            {
                transform.position = Vector3.Lerp(_prevPos, _targetPos, alpha);
            }
            else
            {
                // Short-horizon dead reckoning during single-packet drops (capped at 150ms)
                float extra = Mathf.Min(_elapsed - interpolationTickInterval, 0.15f);
                transform.position = _targetPos + _lastVelocity * extra;
            }
        }
    }
}
