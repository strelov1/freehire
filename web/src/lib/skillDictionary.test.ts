import { describe, expect, it } from 'vitest';
import { canonicalSkills, searchSkillOptions } from './skillDictionary';

const dist = [
  { value: 'solana', label: 'Solana' },
  { value: 'python', label: 'Python' },
  { value: 'go', label: 'Go' },
  { value: 'react', label: 'React' },
];

describe('searchSkillOptions', () => {
  it('finds a skill by its alias before a typo neighbour', () => {
    expect(searchSkillOptions(dist, 'golang').map((o) => o.value)[0]).toBe('go');
  });

  it('tolerates a typo', () => {
    expect(searchSkillOptions(dist, 'pyhton').map((o) => o.value)).toContain('python');
  });

  it('leaves out the skills already taken', () => {
    expect(searchSkillOptions(dist, '', ['python']).map((o) => o.value)).toEqual(['solana', 'go', 'react']);
  });

  it('offers the busiest few before anything is typed', () => {
    expect(searchSkillOptions(dist, '', [], 2).map((o) => o.value)).toEqual(['solana', 'python']);
  });
});

describe('canonicalSkills', () => {
  it('resolves an alias to its tag and keeps a tag as is', () => {
    expect(canonicalSkills('C++')).toEqual(['cpp']);
    expect(canonicalSkills(' GoLang ')).toEqual(['go']);
    expect(canonicalSkills('kubernetes')).toEqual(['kubernetes']);
    expect(canonicalSkills('Some New Thing')).toEqual(['some new thing']);
    expect(canonicalSkills('  ')).toEqual([]);
  });

  it('gives every tag an alias is shared by', () => {
    expect(canonicalSkills('Ruby on Rails')).toEqual(['rails', 'ruby']);
  });

  it('gives a tag once when its aliases repeat in another case', () => {
    expect(canonicalSkills('cGMP')).toEqual(['gmp']);
  });
});
