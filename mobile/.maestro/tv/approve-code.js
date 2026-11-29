// The phone's side of the TV's code sign-in (.maestro/tv/signin.yaml): sign
// in as the test account with its password, then enter the code the TV
// shows (POST /api/v1/me/devices/pair), then sign that phone token out
// again so the run leaves no device behind but the TV's.
var server = "https://movienight.example.com";
var headers = { "Content-Type": "application/json", "X-Requested-With": "movienight" };
var signIn = http.post(server + "/api/v1/auth/password", {
  headers: headers,
  body: JSON.stringify({ username: MAESTRO_TV_USER, password: MAESTRO_TV_PASSWORD, device: "Maestro walkthrough" }),
});
if (signIn.status !== 200) throw new Error("test sign-in failed: " + signIn.status);
var me = json(signIn.body);
var auth = { "Content-Type": "application/json", "X-Requested-With": "movienight", Authorization: "Bearer " + me.token };
var pair = http.post(server + "/api/v1/me/devices/pair", { headers: auth, body: JSON.stringify({ code: CODE }) });
if (pair.status !== 200) throw new Error("entering the code failed: " + pair.status + " " + pair.body);
http.request(server + "/api/v1/me/devices/" + me.device_id, { method: "DELETE", headers: auth });
output.device = json(pair.body).device;
