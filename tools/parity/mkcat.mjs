// A synthetic exercise catalogue in the shape of Garmin's Exercises.json.
import { Profile } from "@garmin/fitsdk";
import { writeFileSync } from "node:fs";
function toConst(camel){const s=camel.replace(/([a-z])([A-Z0-9])/g,"$1_$2").replace(/([0-9])([A-Za-z])/g,"$1_$2").replace(/([A-Z])(?=[A-Z][a-z])/g,"$1_").toUpperCase();return /^[0-9]/.test(s)?`_${s}`:s;}
const muscles=["CHEST","LATS","LOWER_BACK","QUADS","HAMSTRINGS","GLUTES","ABS","TRICEPS","BICEPS","", 5];
let n=0; const pick=()=>muscles[(n=(n*7+3)%muscles.length)];
const categories={};
for(const [k,cat] of Object.entries(Profile.types.exerciseCategory)){
  const ex={}; const names=Profile.types[`${cat}ExerciseName`]??{};
  for(const name of Object.values(names)) ex[toConst(name)]={primaryMuscles:[pick(),pick()],secondaryMuscles:[pick()]};
  ex[toConst(cat)]={primaryMuscles:[pick()],secondaryMuscles:[]};
  categories[toConst(cat)]={exercises:ex};
}
writeFileSync(process.argv[2],JSON.stringify({categories}));
