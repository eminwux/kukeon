import { loginPickLabel, refKey, sameRef, type LoginIdentity, type SecretRef } from "./connectors.mjs";

// The choice of login of a new cell (#2008), offered when its harness has both a kukeon login and this host's
// login: the kukeon login is preselected, this host's can be picked instead. picked is the login chosen, or
// undefined for the preselected one.
export function LoginPickField({ title, choices, picked, disabled, onPick }: {
  title: string;
  choices: [LoginIdentity, LoginIdentity];
  picked?: SecretRef;
  disabled?: boolean;
  onPick: (ref: SecretRef) => void;
}) {
  const current = choices.find(item => picked && sameRef(item.volume, picked)) ?? choices[0];
  return <label className="schema-field login-pick"><span>{title} login</span>
    <select className="select" aria-label={`${title} login`} value={refKey(current.volume)} disabled={disabled}
      onChange={event => { const next = choices.find(item => refKey(item.volume) === event.target.value); if (next) onPick(next.volume); }}>
      {choices.map(item => <option key={refKey(item.volume)} value={refKey(item.volume)}>{loginPickLabel(item)}</option>)}
    </select>
  </label>;
}

// pickedLogin is the login a new cell uses: the one picked, else the preselected first choice.
export function pickedLogin(choices: [LoginIdentity, LoginIdentity], picked?: SecretRef): SecretRef {
  return (choices.find(item => picked && sameRef(item.volume, picked)) ?? choices[0]).volume;
}
