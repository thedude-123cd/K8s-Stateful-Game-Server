// Drop-in Unity C# client calling Nakama Matchmaker RPC (zero Kubernetes credentials on client).
using System;
using System.Text;
using System.Threading.Tasks;
using UnityEngine;
using UnityEngine.Networking;

namespace StatefulGS.DemoBridge
{
    [Serializable]
    public class MatchTicket
    {
        public string gameserver_name;
        public string address;
        public int port;
        public string room_id;
        public string join_token;
        public long expires_at_unix;
    }

    public class AgonesMatchmakerClient : MonoBehaviour
    {
        [Header("Nakama Edge TLS 1.3 Endpoint (Port 7350 via Ingress ONLY)")]
        public string matchmakeUrl = "https://game.local:8443/v2/rpc/find_match_2v2?unwrap";
        public string jwtBearerToken = "";

        public async Task<MatchTicket> RequestMatch2v2Async(string roomId)
        {
            string jsonBody = "{\"room_id\":\"" + roomId + "\"}";
            using (var req = new UnityWebRequest(matchmakeUrl, "POST"))
            {
                req.uploadHandler = new UploadHandlerRaw(Encoding.UTF8.GetBytes(jsonBody));
                req.downloadHandler = new DownloadHandlerBuffer();
                req.SetRequestHeader("Content-Type", "application/json");
                if (!string.IsNullOrEmpty(jwtBearerToken))
                    req.SetRequestHeader("Authorization", "Bearer " + jwtBearerToken);

                var op = req.SendWebRequest();
                while (!op.isDone) await Task.Yield();

                if (req.result != UnityWebRequest.Result.Success)
                    throw new Exception($"Matchmake failed: HTTP {req.responseCode} - {req.error}");

                return JsonUtility.FromJson<MatchTicket>(req.downloadHandler.text);
            }
        }
    }
}
