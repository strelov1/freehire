import { describe, expect, it } from 'vitest';
import {
  certificationFiltersFromParams,
  certificationFiltersToParams,
  certificationIssuerName,
  certificationJobsLabel,
  certificationJobsQuery,
  certificationMeta,
} from './certifications';

describe('certification filters', () => {
  it('reads the list URL and writes it back', () => {
    const filters = certificationFiltersFromParams(
      new URLSearchParams('q=+kube+&issuer=CNCF&category=devops&level=expert&sort=name&page=2&utm=x'),
    );
    expect(filters).toEqual({ q: 'kube', issuer: 'CNCF', category: 'devops', level: 'expert', sort: 'name' });
    expect(certificationFiltersToParams(filters).toString()).toBe(
      'q=kube&issuer=CNCF&category=devops&level=expert&sort=name',
    );
  });

  it('drops values outside the vocabulary and the default sort', () => {
    const filters = certificationFiltersFromParams(new URLSearchParams('category=space&level=guru&sort=demand'));
    expect(certificationFiltersToParams(filters).toString()).toBe('');
  });
});

describe('certificationJobsQuery', () => {
  it('quotes the phrase the count was made with', () => {
    expect(certificationJobsQuery('CKA Kubernetes')).toBe('q=%22CKA+Kubernetes%22');
  });
});

describe('certificationJobsLabel', () => {
  it('says how many open jobs, singular and grouped', () => {
    expect(certificationJobsLabel(1)).toBe('1 open job');
    expect(certificationJobsLabel(12345)).toBe('12,345 open jobs');
    expect(certificationJobsLabel(0)).toBe('0 open jobs');
  });

  it('is nothing when the certification is not counted', () => {
    expect(certificationJobsLabel(null)).toBeNull();
  });
});

describe('certificationMeta', () => {
  it('names the issuer, the level and the category', () => {
    expect(certificationMeta({ issuer: 'ISC2', level: 'expert', category: 'security' })).toBe(
      'ISC2 · Expert · Security',
    );
    expect(certificationMeta({ issuer: 'PeopleCert', category: 'project_management' })).toBe(
      'PeopleCert · Project management',
    );
  });
});

describe('certificationIssuerName', () => {
  it('finds the listed issuer whatever case the URL was typed in', () => {
    const issuers = [{ name: 'AWS' }, { name: 'Cisco' }];
    expect(certificationIssuerName(issuers, 'aws')).toBe('AWS');
    expect(certificationIssuerName(issuers, 'Nobody')).toBe('');
  });
});
